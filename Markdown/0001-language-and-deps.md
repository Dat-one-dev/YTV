# ADR-0001: Language and External Media Dependencies

Status: Accepted

## Decision

- Language: Go. Compiles to a single static binary per platform.
- Stream URL resolution: shell out to `yt-dlp` (external binary), used
  only to extract the direct media URL (`yt-dlp -g <url>`), not for
  downloading. Rationale: yt-dlp's site-extractor coverage is not
  practical to reimplement in Go.
- Decoding: shell out to `ffmpeg` (external binary) to decode compressed
  video into raw frames YTV can render. Rationale: cgo + libav linking
  is far more complex to build/cross-compile than invoking a CLI.
- Distribution: YTV does not embed these binaries in v0.1–v0.5. It
  checks `$PATH` for them and errors clearly if missing. Auto-download
  of pinned, checksum-verified binaries into a user cache dir is a
  Phase 8 packaging concern — see ADR-0002 when written.

## Why not embed from the start

Embedding ffmpeg/yt-dlp via `go:embed` balloons the binary by 80MB+ per
platform and means shipping separate builds per OS/arch immediately.
That's a real feature worth having eventually, but it's a distribution
concern, not a Phase 1–3 concern, and would slow down proving the core
pipeline works at all.

## Reason

Get a working vertical slice (render something) before solving
distribution polish.
