// A deterministic, in-memory media producer. No network or filesystem access
// is needed by the adapter.
package main

import (
	"bytes"
	"context"
	"io"
	"os"

	"github.com/integrated-recorder/adapter-sdk-go/adapter"
	"github.com/integrated-recorder/adapter-sdk-go/protocol"
)

const fixture = "Integrated Recorder SDK stream fixture\n"

type memoryAdapter struct{}

func (*memoryAdapter) Descriptor() protocol.Descriptor {
	return protocol.Descriptor{
		ID: "example-memory-stream", Name: "Memory stream example", Version: "0.1.0",
		ProtocolVersion:     protocol.Version,
		Capabilities:        []string{protocol.CapabilityResolve, protocol.CapabilityMediaStream},
		InputSchema:         protocol.Schema{Fields: []protocol.Field{}},
		ConfigurationSchema: protocol.Schema{Fields: []protocol.Field{}},
		MediaTypes:          []string{"stream"},
	}
}

func (*memoryAdapter) Resolve(context.Context, protocol.ResolveParams) (protocol.ResolveResult, error) {
	return protocol.ResolveResult{Media: protocol.MediaSource{Type: "stream", StreamRef: "fixture-v1"}}, nil
}

func (*memoryAdapter) OpenMediaStream(_ context.Context, p protocol.MediaOpenParams) (io.ReadCloser, error) {
	if p.Type != "stream" || p.StreamRef != "fixture-v1" || p.Resource != nil {
		return nil, adapter.Error("invalid_input", "unknown fixture")
	}
	return io.NopCloser(bytes.NewBufferString(fixture)), nil
}

func main() {
	if err := adapter.Serve(&memoryAdapter{}); err != nil {
		os.Exit(1)
	}
}
