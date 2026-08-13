// Package renderer implements the terminal ANSI truecolor frame renderer.
//
// The renderer knows nothing about where frames come from. It depends only
// on frame.FrameSource and frame.Frame — never on source implementations.
//
// Rendering strategy:
//   - Each pixel maps to one terminal cell.
//   - We use the "lower half block" character (▄, U+2584) with a foreground
//     colour for the bottom pixel and a background colour for the top pixel.
//     This packs 2 vertical pixels into 1 terminal row, doubling effective
//     vertical resolution. For Phase 1, each terminal row maps to a single
//     pixel row with a solid block (█) so sizing is straightforward.
//   - We write each row's ANSI codes and characters into a single
//     strings.Builder, then write the whole frame to stdout in one call.
//     This minimises tearing from partial writes.
//   - Frame timing uses time.NewTicker with a monotonic clock — no drift
//     accumulation over time.
package renderer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ytv/internal/frame"
)

const (
	// DefaultFPS is used when no FPS is specified or detected.
	DefaultFPS = 30
)

// Renderer reads frames from a FrameSource and writes them to out at
// the configured FPS using ANSI truecolor escape codes.
//
// Run blocks until ctx is cancelled or an unrecoverable error occurs.
// On return, the caller is responsible for terminal cleanup (via terminal.Restore).
type Renderer struct {
	src frame.FrameSource
	out io.Writer
	fps int
}

// New creates a Renderer. src is the frame producer; out is the output
// (normally os.Stdout, but can be any io.Writer for testing).
// fps is the target frame rate; pass DefaultFPS if unknown.
func New(src frame.FrameSource, out io.Writer, fps int) *Renderer {
	if fps <= 0 {
		fps = DefaultFPS
	}
	return &Renderer{src: src, out: out, fps: fps}
}

// Run starts the render loop. It returns when ctx is cancelled or a fatal
// error occurs. A context.Canceled return is normal shutdown; any other
// error indicates a problem.
func (r *Renderer) Run(ctx context.Context) error {
	ticker := time.NewTicker(time.Second / time.Duration(r.fps))
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			f, err := r.src.NextFrame(ctx)
			if err != nil {
				// Propagate io.EOF unwrapped: it signals clean video end,
				// not an error. The caller uses errors.Is(err, io.EOF).
				if errors.Is(err, io.EOF) {
					return io.EOF
				}
				return fmt.Errorf("renderer: NextFrame: %w", err)
			}
			if err := r.renderFrame(f); err != nil {
				return fmt.Errorf("renderer: write: %w", err)
			}
		}
	}
}

// renderFrame encodes a single Frame as ANSI truecolor and writes it to out.
//
// Encoding:
//
//	ESC[H          — move cursor to top-left (avoids clearing/blanking)
//	ESC[38;2;R;G;Bm — set foreground colour (used for █ block character)
//	ESC[0m         — reset attributes at end of each row
//
// We use the full-block character (█) so each pixel = one terminal cell.
// One terminal row = one pixel row. This is the simplest correct approach
// for Phase 1; Phase 2+ can switch to half-block for 2x vertical resolution.
func (r *Renderer) renderFrame(f frame.Frame) error {
	var sb strings.Builder
	// Pre-allocate: each cell needs ~20 bytes for ANSI codes + 3 bytes for UTF-8 █.
	sb.Grow(f.Width*f.Height*24 + f.Height*8)

	// Move to top-left without clearing — avoids a full-screen blank flash.
	sb.WriteString("\033[H")

	for y := 0; y < f.Height; y++ {
		prevR, prevG, prevB := uint8(255), uint8(255), uint8(255) // impossible initial value forces first write
		colorSet := false

		for x := 0; x < f.Width; x++ {
			p := f.Pixels[y*f.Width+x]

			// Only emit a new colour escape if it changed — reduces write volume.
			if !colorSet || p.R != prevR || p.G != prevG || p.B != prevB {
				fmt.Fprintf(&sb, "\033[38;2;%d;%d;%dm", p.R, p.G, p.B)
				prevR, prevG, prevB = p.R, p.G, p.B
				colorSet = true
			}

			// Full block — fills entire cell with foreground colour.
			sb.WriteString("█")
		}

		// Reset attributes and emit newline after each row.
		sb.WriteString("\033[0m\r\n")
	}

	_, err := io.WriteString(r.out, sb.String())
	return err
}
