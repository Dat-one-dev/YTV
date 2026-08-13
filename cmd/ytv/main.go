// YTV — terminal-native streaming video player.
// Phase 1/2/3: synthetic pattern, local file, or URL streaming.
//
// Startup sequence:
//  1. Set up panic handler (guarantees terminal restore on any panic).
//  2. Set up terminal (raw mode, alternate screen, hidden cursor).
//  3. Defer terminal.Restore (guarantees restore on all exits).
//  4. Start raw-stdin reader goroutine (raw mode kills SIGINT; we detect
//     Ctrl+C as byte 0x03 from stdin and cancel the context ourselves).
//  5. Query terminal size, choose frame source (stream/local/synthetic).
//  6. Run render loop until context is cancelled or source is exhausted.
//  7. Restore terminal and exit cleanly.
//
// Usage:
//
//	ytv                   — synthetic test pattern (Phase 1)
//	ytv <file>            — local video file via ffmpeg (Phase 2)
//	ytv <http(s)://url>   — stream URL via yt-dlp + ffmpeg (Phase 3)
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"ytv/internal/frame"
	"ytv/internal/renderer"
	"ytv/internal/source"
	"ytv/internal/terminal"
)

func main() {
	// ── Panic guard ───────────────────────────────────────────────────────────
	// Captures term so Restore() is called even if a panic happens after
	// terminal setup. Re-panics so the stack trace is still visible.
	var term *terminal.Terminal
	defer func() {
		if r := recover(); r != nil {
			if term != nil {
				term.Restore()
			}
			panic(r)
		}
	}()

	// ── Terminal setup ────────────────────────────────────────────────────────
	var err error
	term, err = terminal.Setup()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ytv: terminal setup failed: %v\n", err)
		os.Exit(1)
	}
	defer term.Restore()

	// ── Context + raw-stdin Ctrl+C detection ──────────────────────────────────
	//
	// ROOT CAUSE OF THE ORIGINAL BUG:
	// golang.org/x/term's MakeRaw clears the ISIG termios flag. With ISIG
	// cleared, the kernel no longer converts Ctrl+C (byte 0x03) into SIGINT.
	// signal.Notify() therefore never fires, cancel() is never called, and the
	// render loop runs forever.
	//
	// FIX: read raw stdin bytes in a goroutine. When we see 0x03 (Ctrl+C) or
	// q/Q we cancel the context ourselves. This is portable, requires no
	// platform-specific termios hacking, and gives us keyboard input
	// infrastructure for Phase 7.
	//
	// NOTE: 0x1b is deliberately NOT a quit trigger here. Terminals emit
	// multi-byte escape sequences (CSI focus reports, bracket-paste starts,
	// etc.) whose first byte is 0x1b; treating that byte alone as "quit"
	// made playback exit silently and instantly if such a sequence arrived
	// at startup. Ctrl+C and q/Q remain the quit keys.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		in := term.InputReader()
		buf := make([]byte, 1)
		for {
			_, err := in.Read(buf)
			if err != nil {
				// stdin closed or error — treat as shutdown request.
				cancel()
				return
			}
			switch buf[0] {
			case 0x03, // Ctrl+C (ETX)
				'q', 'Q':
				cancel()
				return
			}
		}
	}()

	// ── Pipeline setup ────────────────────────────────────────────────────────
	cols, rows := term.Size()
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	// Reserve one row for status/prompt, avoiding scroll on narrow terminals.
	renderRows := rows - 1

	arg := ""
	if len(os.Args) >= 2 {
		arg = os.Args[1]
	}

	var src frame.FrameSource
	fps := renderer.DefaultFPS

	switch {
	case strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://"):
		// ── URL streaming mode (Phase 3) ──────────────────────────────────────
		streamSrc, detectedFPS, err := source.NewStream(ctx, arg, cols, renderRows)
		if err != nil {
			// Ctrl+C during URL resolution is a clean shutdown, not an error.
			if errors.Is(err, context.Canceled) {
				return
			}
			term.Restore()
			fmt.Fprintf(os.Stderr, "ytv: %v\n", err)
			os.Exit(1)
		}
		defer streamSrc.Close()
		src = streamSrc
		fps = detectedFPS

	case arg != "":
		// ── Local file mode (Phase 2) ─────────────────────────────────────────
		localSrc, detectedFPS, err := source.NewLocal(ctx, arg, cols, renderRows)
		if err != nil {
			term.Restore()
			fmt.Fprintf(os.Stderr, "ytv: %v\n", err)
			os.Exit(1)
		}
		defer localSrc.Close()
		src = localSrc
		fps = detectedFPS

	default:
		// ── Synthetic mode (Phase 1) ──────────────────────────────────────────
		src = source.NewSynthetic(cols, renderRows)
	}

	// ── Render loop ───────────────────────────────────────────────────────────
	rend := renderer.New(src, os.Stdout, fps)
	if err := rend.Run(ctx); err != nil &&
		!errors.Is(err, context.Canceled) &&
		!errors.Is(err, io.EOF) {
		term.Restore()
		fmt.Fprintf(os.Stderr, "ytv: render error: %v\n", err)
		os.Exit(1)
	}

	// Normal exit: deferred term.Restore() cleans up.
}
