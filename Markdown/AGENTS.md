# YTV Agent Instructions

## Project

YTV is a terminal-native streaming video player built around a rolling,
ephemeral buffer, written in Go.

Core concept: Fetch → Buffer → Decode → Render → Discard.
It is NOT a video downloader. It should never accumulate full media files
by default.

---

## Rules

### 1. Do not overengineer
Implement the smallest correct solution for the current task. No
frameworks, no premature abstractions, no dependencies that don't solve
a requirement that exists right now.

### 2. Do not implement future features early
No playlists, subtitles, accounts, GUI, plugin systems, or cloud infra
unless explicitly requested in the current task.

### 3. Preserve the architecture
Pipeline: Source → Buffer → Decoder → Frame Queue → Renderer (audio is a
separate parallel pipeline). Do not couple network code to rendering,
decoder code to terminal UI, or terminal input to network code. The
renderer must only depend on a frame interface, never on where frames
came from.

### 4. Bounded storage
Any temporary media storage must have an explicit size/time limit.
Consumed data must be released. Never let YTV become an unbounded
downloader.

### 5. Memory safety
Never load an entire video into memory. Use streams, bounded queues,
ring buffers, incremental decoding.

### 6. Terminal safety
Always restore terminal state (cursor visibility, input mode, terminal
attributes, alternate screen) on exit — including on error or panic.
This is non-negotiable; a bug here breaks the user's shell.

### 7. Error handling
Never silently swallow errors. Every error should say what failed,
which subsystem it's from, and whether retry is possible.

### 8. Dependencies
Before adding one: explain why it's needed, check if stdlib solves it,
check the license, prefer mature/maintained libraries, avoid duplicating
functionality already present. Ask before adding anything that shells
out to or bundles an external binary (ffmpeg, yt-dlp) — that's a
separate decision, see docs/decisions/.

### 9. Testing
Each subsystem should be testable independently where practical (buffer,
renderer, timing, terminal-state restoration).

### 10. Git
Focused commits with conventional messages, e.g. `feat(renderer): add
ANSI frame renderer`. Not `update stuff`. Don't touch unrelated code.
Don't delete working code to "simplify" unless asked.

### 11. Before coding
Read PLAN.md, ARCHITECTURE.md, and any relevant docs/decisions/*.md.
Then look at what's already in the repo — don't assume it's empty.

### 12. Before large changes
State what will change, why, which files, and what could break. Then
implement.

### 13. Definition of done
Before saying a task is complete: build it, run relevant tests, check
for obvious regressions, state what changed, state what's still missing.
Never claim something works without having actually run it.

### 14. One task at a time
Do only the current task. Do not start the next phase unprompted. Stop
and report when the current task is done.
