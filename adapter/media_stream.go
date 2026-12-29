package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"

	"github.com/integrated-recorder/adapter-sdk-go/protocol"
)

// MediaStreamProvider opens an original-byte stream in a fresh adapter
// process. The reference must be usable independently of the resolve process.
// Readers should honor cancellation and release their resources on Close.
// packet_stream bytes include their RFC 4571 length prefixes.
type MediaStreamProvider interface {
	OpenMediaStream(context.Context, protocol.MediaOpenParams) (io.ReadCloser, error)
}

// Each producer process serves at most one stream. Reads are sequential and
// offsets are checked against the exact number of bytes already returned.
type mediaStreamSession struct {
	reader io.ReadCloser
	offset uint64
	opened bool
	failed bool
}

func (s *mediaStreamSession) close() {
	reader := s.reader
	s.reader = nil
	if reader != nil {
		// A faulty adapter must not prevent protocol shutdown.
		defer func() { _ = recover() }()
		_ = reader.Close()
	}
}

func strictMediaParams(raw json.RawMessage, dst any) bool {
	if len(raw) == 0 || !json.Valid(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '{'
}

func (s *mediaStreamSession) dispatch(ctx context.Context, a Adapter, d protocol.Descriptor, req protocol.Request) (response protocol.Response, handled bool) {
	if req.Method != protocol.MethodMediaOpen && req.Method != protocol.MethodMediaRead {
		return protocol.Response{}, false
	}
	defer func() {
		if recover() != nil {
			s.close()
			s.failed = true
			response = failure(req, "internal_error", "adapter media stream failed")
			handled = true
		}
	}()
	if req.ProtocolVersion != protocol.Version {
		return failure(req, "unsupported_protocol_version", "protocol version is not supported"), true
	}
	provider, ok := a.(MediaStreamProvider)
	if !ok || !has(d, protocol.CapabilityMediaStream) {
		return failure(req, "unsupported_method", "method is not supported"), true
	}
	if req.Method == protocol.MethodMediaOpen {
		var p protocol.MediaOpenParams
		if s.opened || !strictMediaParams(req.Params, &p) || !protocol.ValidStreamRef(p.Type, p.StreamRef) ||
			protocol.ValidateResourceRef(p.Resource) != nil || !mediaTypeDeclared(d, p.Type) {
			return failure(req, "invalid_params", "media stream parameters are invalid"), true
		}
		reader, err := provider.OpenMediaStream(ctx, p)
		if err != nil || reader == nil {
			if reader != nil {
				s.reader = reader
				s.close()
			}
			return failure(req, "internal_error", "adapter media stream failed"), true
		}
		s.reader, s.opened = reader, true
		return success(req, protocol.MediaOpenResult{Ready: true}), true
	}
	var p struct {
		Offset *uint64 `json:"offset"`
		Limit  int     `json:"limit"`
	}
	if !strictMediaParams(req.Params, &p) || p.Offset == nil || *p.Offset != s.offset ||
		p.Limit < 1 || p.Limit > protocol.MaxMediaReadBytes {
		return failure(req, "invalid_params", "media read parameters are invalid"), true
	}
	if !s.opened {
		return failure(req, "stream_not_open", "media stream is not open"), true
	}
	if s.failed {
		return failure(req, "internal_error", "adapter media stream failed"), true
	}
	if s.reader == nil {
		return success(req, protocol.MediaReadResult{Offset: s.offset, EOF: true}), true
	}
	buf := make([]byte, p.Limit)
	n, err := s.reader.Read(buf)
	if n < 0 || n > len(buf) || (n == 0 && err != io.EOF) || uint64(n) > math.MaxUint64-s.offset {
		s.close()
		// A failed producer cannot be resumed as a clean EOF.
		s.failed = true
		return failure(req, "internal_error", "adapter media stream failed"), true
	}
	result := protocol.MediaReadResult{Offset: s.offset, Data: buf[:n], EOF: err == io.EOF}
	s.offset += uint64(n)
	if err != nil {
		// io.Reader may return data and a terminal error together. Deliver the
		// valid prefix first, then fail the following pull without leaking err.
		s.failed = !result.EOF
		s.close()
	}
	return success(req, result), true
}

func mediaTypeDeclared(d protocol.Descriptor, mediaType string) bool {
	for _, t := range d.MediaTypes {
		if t == mediaType {
			return true
		}
	}
	return false
}
