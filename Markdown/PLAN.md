# YTV — Plan

## Vision

A terminal-native video player. Given a URL, YTV fetches media, keeps a
small rolling buffer, decodes it, renders frames in the terminal, keeps
fetching ahead, and discards what's already played.

> Stream, buffer, play, discard.

Not a downloader, not a GUI player, not a YouTube clone.

## Language / stack

Go. Single static binary. External heavy lifting (stream extraction via
yt-dlp, decoding via ffmpeg) is shelled out to, not reimplemented —
see docs/decisions/0001-language-and-deps.md.

## Phases (do not mix these)

- **Phase 0 — Skeleton**: repo structure, interfaces, no logic yet.
- **Phase 1 — Terminal renderer**: synthetic frames → terminal, 30 FPS,
  no network, no real media. (This is TASK 001, start here.)
- **Phase 2 — Local media**: play a local test video file through the
  same renderer. Still no network.
- **Phase 3 — Streaming**: real URL → yt-dlp resolves stream → ffmpeg
  decodes → renderer displays.
- **Phase 4 — Rolling buffer**: bounded buffer, producer/consumer,
  discard policy, buffer state (EMPTY/BUFFERING/PLAYING/STARVING).
- **Phase 5 — Audio**: separate pipeline, timestamp-synced.
- **Phase 6 — Reliability**: network stalls, reconnects, decoder errors,
  terminal resize, dropped frames.
- **Phase 7 — UX**: controls, status bar, config, help text.
- **Phase 8 — Packaging**: cross-platform builds, dependency
  bootstrapping (auto-download ffmpeg/yt-dlp if missing).

## Definition of done (per feature)

Compiles, has tests where practical, handles errors, doesn't leak memory
or accumulate unbounded storage, survives terminal resize, documented.

## Current priority

Only Phase 1. Milestone: render a synthetic 30 FPS test pattern in the
terminal, handle Ctrl+C cleanly, restore terminal state perfectly. Do
not touch networking, ffmpeg, or yt-dlp until this works.
