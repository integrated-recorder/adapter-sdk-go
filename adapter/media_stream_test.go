package adapter

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/integrated-recorder/adapter-sdk-go/protocol"
)

type streamTestAdapter struct {
	*testAdapter
	reader io.ReadCloser
}

func (a *streamTestAdapter) OpenMediaStream(_ context.Context, _ protocol.MediaOpenParams) (io.ReadCloser, error) {
	return a.reader, nil
}

func newStreamTestAdapter(reader io.ReadCloser) *streamTestAdapter {
	a := newTestAdapter()
	a.descriptor.Capabilities = append(a.descriptor.Capabilities, protocol.CapabilityMediaStream)
	a.descriptor.MediaTypes = []string{"stream", "packet_stream", "mpegts"}
	a.resolve = func(context.Context, protocol.ResolveParams) (protocol.ResolveResult, error) {
		return protocol.ResolveResult{Media: protocol.MediaSource{Type: "stream", StreamRef: "fixture-v1"}}, nil
	}
	return &streamTestAdapter{testAdapter: a, reader: reader}
}

func serveMediaRequests(t *testing.T, a Adapter, requests []protocol.Request) []protocol.Response {
	t.Helper()
	var input, output strings.Builder
	for _, req := range requests {
		if err := protocol.WriteRequest(&input, req); err != nil {
			t.Fatal(err)
		}
	}
	if err := ServeIO(context.Background(), a, strings.NewReader(input.String()), &output); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(strings.NewReader(output.String()))
	responses := make([]protocol.Response, 0, len(requests))
	for range requests {
		response, err := protocol.ReadResponse(reader)
		if err != nil {
			t.Fatal(err)
		}
		responses = append(responses, response)
	}
	return responses
}

func mediaRequest(method, params string) protocol.Request {
	return protocol.Request{ProtocolVersion: protocol.Version, ID: "test", Method: method, Params: json.RawMessage(params)}
}

func TestMediaStreamSplitAndEOF(t *testing.T) {
	a := newStreamTestAdapter(io.NopCloser(strings.NewReader("abcdef")))
	responses := serveMediaRequests(t, a, []protocol.Request{
		mediaRequest(protocol.MethodDescribe, ""),
		mediaRequest(protocol.MethodResolve, `{"input":{}}`),
		mediaRequest(protocol.MethodMediaOpen, `{"type":"stream","stream_ref":"fixture-v1"}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":3}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":3,"limit":2}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":5,"limit":3}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":6,"limit":1}`),
		mediaRequest(protocol.MethodShutdown, ""),
	})
	for _, response := range responses {
		if response.Error != nil {
			t.Fatalf("unexpected error: %#v", response.Error)
		}
	}
	var resolved protocol.ResolveResult
	if json.Unmarshal(responses[1].Result, &resolved) != nil || resolved.Media.StreamRef != "fixture-v1" || resolved.Media.ManifestURL != "" {
		t.Fatalf("resolve = %s", responses[1].Result)
	}
	var ready protocol.MediaOpenResult
	if json.Unmarshal(responses[2].Result, &ready) != nil || !ready.Ready {
		t.Fatalf("open = %s", responses[2].Result)
	}
	for i, want := range []struct {
		offset uint64
		data   string
		eof    bool
	}{
		{0, "abc", false}, {3, "de", false}, {5, "f", false}, {6, "", true},
	} {
		var result protocol.MediaReadResult
		if json.Unmarshal(responses[i+3].Result, &result) != nil || result.Offset != want.offset || string(result.Data) != want.data || result.EOF != want.eof {
			t.Fatalf("read %d = %s", i, responses[i+3].Result)
		}
	}
}

func TestMediaStreamRejectsInvalidRequests(t *testing.T) {
	a := newStreamTestAdapter(io.NopCloser(strings.NewReader("abc")))
	requests := []protocol.Request{
		mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":1}`),
		mediaRequest(protocol.MethodMediaOpen, `{"type":"stream","stream_ref":"https://secret.invalid"}`),
		mediaRequest(protocol.MethodMediaOpen, `{"type":"hls","stream_ref":"fixture"}`),
		mediaRequest(protocol.MethodMediaOpen, `{"type":"stream","stream_ref":"fixture-v1"}`),
		mediaRequest(protocol.MethodMediaOpen, `{"type":"stream","stream_ref":"fixture-v1"}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":1,"limit":1}`),
		mediaRequest(protocol.MethodMediaRead, `{"limit":1}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":262145}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":0}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":1,"extra":true}`),
		mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":1}`),
	}
	responses := serveMediaRequests(t, a, requests)
	for i, response := range responses {
		if i == 3 || i == 10 {
			if response.Error != nil {
				t.Fatalf("request %d: %#v", i, response.Error)
			}
		} else if response.Error == nil || strings.Contains(response.Error.Message, "secret") {
			t.Fatalf("request %d: %#v", i, response)
		}
	}
}

type brokenMediaReader struct {
	closed bool
	err    error
}

func (r *brokenMediaReader) Read([]byte) (int, error) { return 0, r.err }
func (r *brokenMediaReader) Close() error             { r.closed = true; return nil }

func TestMediaStreamFailureDoesNotLeakOrBecomeEOF(t *testing.T) {
	for _, err := range []error{nil, errors.New("private source credentials")} {
		reader := &brokenMediaReader{err: err}
		responses := serveMediaRequests(t, newStreamTestAdapter(reader), []protocol.Request{
			mediaRequest(protocol.MethodMediaOpen, `{"type":"stream","stream_ref":"fixture-v1"}`),
			mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":1}`),
			mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":1}`),
		})
		if !reader.closed {
			t.Fatal("failed reader not closed")
		}
		for _, response := range responses[1:] {
			if response.Error == nil || strings.Contains(response.Error.Message, "private") {
				t.Fatalf("failure = %#v", response)
			}
		}
	}
}

type prefixThenErrorReader struct{ brokenMediaReader }

func (r *prefixThenErrorReader) Read(dst []byte) (int, error) {
	return copy(dst, "tail"), r.err
}

func TestMediaStreamPreservesDataReturnedWithTerminalError(t *testing.T) {
	for _, terminal := range []error{io.EOF, errors.New("private endpoint")} {
		reader := &prefixThenErrorReader{brokenMediaReader{err: terminal}}
		replies := serveMediaRequests(t, newStreamTestAdapter(reader), []protocol.Request{
			mediaRequest(protocol.MethodMediaOpen, `{"type":"stream","stream_ref":"fixture-v1"}`),
			mediaRequest(protocol.MethodMediaRead, `{"offset":0,"limit":4}`),
			mediaRequest(protocol.MethodMediaRead, `{"offset":4,"limit":4}`),
		})
		var first protocol.MediaReadResult
		if !reader.closed || json.Unmarshal(replies[1].Result, &first) != nil ||
			string(first.Data) != "tail" || first.EOF != (terminal == io.EOF) {
			t.Fatal("lost or misclassified final bytes")
		}
		if terminal != io.EOF {
			if replies[2].Error == nil || strings.Contains(replies[2].Error.Message, "private") {
				t.Fatal("terminal failure was lost or leaked")
			}
		} else if replies[2].Error != nil {
			t.Fatal("clean EOF reported as an error")
		}
	}
}

func TestMediaStreamDescriptorAndLocatorValidation(t *testing.T) {
	a := newStreamTestAdapter(io.NopCloser(strings.NewReader("")))
	if err := Validate(a); err != nil {
		t.Fatal(err)
	}
	a.descriptor.Capabilities = []string{protocol.CapabilityResolve}
	if Validate(a) == nil {
		t.Fatal("undeclared provider accepted")
	}
	legacy := newTestAdapter()
	legacy.descriptor.Capabilities = append(legacy.descriptor.Capabilities, protocol.CapabilityMediaStream)
	if Validate(legacy) == nil {
		t.Fatal("missing provider accepted")
	}
	d := a.descriptor
	d.Capabilities = append(d.Capabilities, protocol.CapabilityMediaStream)
	for _, source := range []protocol.MediaSource{
		{Type: "stream", StreamRef: "fixture", ManifestURL: "https://example.test"},
		{Type: "stream", StreamRef: "../unsafe/path"},
		{Type: "stream", StreamRef: strings.Repeat("a", 4097)},
		{Type: "stream", StreamRef: "fixture", Headers: map[string]string{"Authorization": "secret"}},
		{Type: "stream", StreamRef: "fixture", ArchivePolicy: &protocol.ArchivePolicy{SourceURI: "public"}},
	} {
		if validateMedia(source, d) == nil {
			t.Fatalf("accepted %#v", source)
		}
	}
	if validateMedia(protocol.MediaSource{Type: "stream", StreamRef: "fixture"}, d) != nil {
		t.Fatal("valid stream rejected")
	}
}

func TestResolveAdditionalStreams(t *testing.T) {
	for _, source := range []protocol.MediaSource{
		{
			Type: "stream", StreamRef: "main-ref",
			AdditionalStreams: []protocol.StreamTrack{{TrackID: "audio", StreamRef: "audio-ref"}},
		},
		{
			Type: "stream", ManifestURL: "https://media.example/main",
			Headers:           map[string]string{"Authorization": "primary-only"},
			AdditionalStreams: []protocol.StreamTrack{{TrackID: "audio", URL: "https://media.example/audio"}},
		},
	} {
		a := newStreamTestAdapter(io.NopCloser(strings.NewReader("fixture")))
		a.resolve = func(context.Context, protocol.ResolveParams) (protocol.ResolveResult, error) {
			return protocol.ResolveResult{Media: source}, nil
		}
		responses := serveMediaRequests(t, a, []protocol.Request{mediaRequest(protocol.MethodResolve, `{"input":{}}`)})
		if responses[0].Error != nil {
			t.Fatalf("resolve: %#v", responses[0].Error)
		}
		var result protocol.ResolveResult
		if json.Unmarshal(responses[0].Result, &result) != nil || len(result.Media.AdditionalStreams) != 1 ||
			result.Media.AdditionalStreams[0] != source.AdditionalStreams[0] {
			t.Fatalf("resolve result: %s", responses[0].Result)
		}
		if strings.Contains(string(responses[0].Result), `"track_id":"audio","headers"`) {
			t.Fatal("primary headers leaked to an additional track")
		}
	}
}

func TestResolveRejectsInvalidAdditionalStreams(t *testing.T) {
	ref := func(id, ref string) protocol.StreamTrack { return protocol.StreamTrack{TrackID: id, StreamRef: ref} }
	url := func(id, url string) protocol.StreamTrack { return protocol.StreamTrack{TrackID: id, URL: url} }
	for _, source := range []protocol.MediaSource{
		{Type: "mpegts", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("audio", "a")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("main", "a")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("Audio", "a")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("audio", "main")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("audio", "a"), ref("audio", "b")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("audio", "a"), ref("video", "a")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{url("audio", "https://media.example/audio")}},
		{Type: "stream", ManifestURL: "https://media.example/main", AdditionalStreams: []protocol.StreamTrack{ref("audio", "a")}},
		{Type: "stream", ManifestURL: "https://media.example/main", AdditionalStreams: []protocol.StreamTrack{url("audio", "https://user@media.example/audio")}},
		{Type: "stream", ManifestURL: "https://media.example/main", AdditionalStreams: []protocol.StreamTrack{url("audio", "/relative")}},
		{Type: "stream", ManifestURL: "https://media.example/main", AdditionalStreams: []protocol.StreamTrack{url("audio", "https://media.example/main")}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{{TrackID: "audio", URL: "https://media.example/audio", StreamRef: "a"}}},
		{Type: "stream", StreamRef: "main", AdditionalStreams: []protocol.StreamTrack{ref("a", "1"), ref("b", "2"), ref("c", "3"), ref("d", "4"), ref("e", "5"), ref("f", "6"), ref("g", "7"), ref("h", "8")}},
	} {
		a := newStreamTestAdapter(io.NopCloser(strings.NewReader("")))
		a.resolve = func(context.Context, protocol.ResolveParams) (protocol.ResolveResult, error) {
			return protocol.ResolveResult{Media: source}, nil
		}
		responses := serveMediaRequests(t, a, []protocol.Request{mediaRequest(protocol.MethodResolve, `{"input":{}}`)})
		if responses[0].Error == nil || responses[0].Error.Code != "invalid_result" {
			t.Fatalf("accepted invalid source %#v: %#v", source, responses[0])
		}
	}
}
