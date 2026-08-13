# YTV Architecture

## Pipeline

```
Source Resolver -> Stream Fetcher -> Rolling Buffer -> Decoder -> Frame Queue -> Terminal Renderer
```

Audio runs as a separate parallel pipeline from the same buffered media,
synced by timestamp, never blocking the video render loop.

## Principle

No subsystem knows more than it needs to about another.

- The **renderer** receives frames through an interface. It doesn't know
  if they came from a synthetic generator, a local file, or a network
  stream.
- The **buffer** manages media data. It doesn't know about terminal
  cells or ANSI codes.
- The **source resolver** (yt-dlp shellout, later) doesn't know anything
  about rendering.

## Concurrency

Fetch → buffer → decode → render runs as a pipeline of goroutines
connected by bounded channels. The renderer must never block
synchronously on a network call.

## Backpressure

All queues are bounded. If downstream can't keep up, upstream slows
down or discards per policy — never unbounded growth.

## Frame interface (conceptual, Phase 1)

Something like:

```go
type FrameSource interface {
    NextFrame(ctx context.Context) (Frame, error)
}

type Renderer interface {
    Render(f Frame) error
}
```

Phase 1 implements a synthetic FrameSource only. Phase 2/3 add real
implementations without changing the Renderer.

## Future extensibility (not now)

Should eventually support multiple sources, multiple renderers,
different decoders. Do not build a plugin system for this yet — it's
premature until there's a second real implementation of each interface.
