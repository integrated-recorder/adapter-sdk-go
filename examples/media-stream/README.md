# In-memory media stream

Build the example from the SDK root.

```sh
go build -o /tmp/ir-sdk-memory-stream ./examples/media-stream
```

The adapter resolves an empty input object to a `stream` source with the
opaque reference `fixture-v1`. A fresh producer instance opens that reference
and returns the exact bytes `Integrated Recorder SDK stream fixture\n`.
The fixture is a finite byte stream and has no HLS playback projection.

Implement `adapter.MediaStreamProvider` and declare `media_stream` to
provide a stream. The returned `io.ReadCloser` is read sequentially and
closed at EOF or shutdown. Readers should honor context cancellation.
