# Media streams

An adapter may declare the `media_stream` capability and implement
`adapter.MediaStreamProvider`. Resolve returns a `MediaSource` with exactly
one locator. For a producer, use `stream_ref` in place of `manifest_url`.
The supported producer types are `stream`, `packet_stream`, and `mpegts`.
References contain 1–4096 ASCII letters, digits, dots, underscores, tildes,
or hyphens. They must work in a fresh instance of the same adapter. Treat them
as opaque identifiers and avoid embedding credentials. Producer sources do not
accept HTTP headers, request or refresh policies, or historical availability.

## Choosing an output

Choose by the boundary the adapter can actually preserve. Negotiation,
manifest updates, retries and ordered delivery belong to the source adapter.
Core may split or coalesce reads without changing the delivered bytes.

| Type | Producer output | Core handling |
| --- | --- | --- |
| `stream` | Arbitrary ordered bytes, including unknown containers, WebM or initialization data followed by fMP4 fragments | Bounded byte extents with an offset per track. No synthetic timing. |
| `packet_stream` | Two-byte big-endian length followed by exactly that many bytes per packet, including zero-length packets (RFC 4571). A WebRTC receiver can emit RTP this way. | Preserves prefixes and packet boundaries, rejects a truncated final packet. |
| `mpegts` | Continuous single-program 188-byte MPEG-TS with recurring program tables and a valid PCR clock | Timed, byte-preserving extents. Playback depends on the codecs. |

Use ordinary `hls` with a playlist URL for HLS. URL-backed sources need
no producer capability. Use the matching Core and SDK versions before
enabling a producer. An older Core may reject the new descriptor or media
types. See [the executable example](../examples/media-stream/).

## Opening and reading

Core starts a fresh adapter, checks its descriptor, and sends `media.open`
with `type`, `stream_ref`, and an optional `resource`. A matching producer
receives the resource-scoped `configuration`, `secrets` and `state` as in
`resolve`. Keep these values out of references, diagnostics and media.
A successful response
contains `{"ready":true}`. The SDK calls `OpenMediaStream` and owns closing
the returned reader. The producer process serves one stream.

Core pulls `media.read` with an unsigned byte `offset` and a `limit` from
1 through 262144. The response contains the same `offset`, `data` encoded
as standard padded base64, and an `eof` boolean. Offsets count original
bytes, including RFC 4571 two-byte packet length prefixes. An empty response
is allowed only at EOF. Reads are sequential and offsets must match the
number of bytes already returned. A failed read terminates the stream.
Shutdown closes the reader. Implementations should honor context cancellation
and return errors without embedding source data in diagnostics.

## Multiple tracks

For type `stream`, the primary locator is the `main` track. Add up to seven
independent `additional_streams`, each with a unique `track_id` matching
`^[a-z][a-z0-9_-]{0,31}$` and one locator. The name `main` is reserved.
Use `url` for an HTTP(S) source or `stream_ref` for a producer. All tracks
must use the same locator family as the primary, and locators must be unique.
URLs must be absolute and cannot contain user information.

```go
media := protocol.MediaSource{
    Type: "stream", StreamRef: "video-source",
    AdditionalStreams: []protocol.StreamTrack{
        {TrackID: "audio", StreamRef: "audio-source"},
    },
}
```

Each producer track is opened in its own fresh process using the same
resource and type `stream`, with that track's reference. The adapter must
resolve each reference independently. Additional URL tracks never inherit
the primary's HTTP headers or request policy.
