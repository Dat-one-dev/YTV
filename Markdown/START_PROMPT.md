# Kickoff Prompt

Paste this to your agent (DeepSeek in OpenCode) as the very first message in the project.

---

You are building YTV, a terminal-native video streaming player, written in Go.

Before writing any code, read these files in this repo, in order:
1. AGENTS.md — your operating rules, read this fully, follow it strictly
2. PLAN.md — product vision and phases
3. ARCHITECTURE.md — subsystem boundaries

Do NOT start on the full project. Your first and only task right now is TASK 001:

TASK 001 — Project skeleton + terminal proof of concept

Goal: a Go program that:
1. Initializes the terminal (raw mode, alternate screen, hide cursor)
2. Generates a synthetic moving test pattern (e.g. a color gradient or moving
   bar) as in-memory frames — NO video file, NO network, NO ffmpeg/yt-dlp yet
3. Renders those frames to the terminal using ANSI truecolor escape codes at
   a steady 30 FPS using a monotonic clock for timing
4. Handles Ctrl+C (SIGINT) and any fatal error by fully restoring the
   terminal to its original state before exiting — this must work even on
   panic
5. Has a basic go.mod, a cmd/ytv/main.go entrypoint, and a clean internal/
   package layout separating "renderer" from "frame source" (even though
   the only frame source right now is synthetic)

Constraints:
- No third-party dependencies beyond a terminal-control library if needed
  (e.g. golang.org/x/term) — justify anything you add
- No ffmpeg, no yt-dlp, no network code — that's later phases, explicitly
  out of scope right now
- The renderer must not know or care that the frames are synthetic — it
  should take frames through an interface that a real decoder could
  satisfy later

When done:
- Tell me exactly which files you created/changed
- Tell me how to build and run it
- Tell me what you did NOT implement and why
- Do not claim it works if you haven't actually run `go build` and `go run`

Wait for my review before starting any other task.
