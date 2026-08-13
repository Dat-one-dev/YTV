// Package source provides frame sources (implementations of frame.FrameSource).
// Phase 1 only: the synthetic source generates test patterns in memory.
// No file I/O, no network, no ffmpeg.
package source

import (
	"context"
	"math"

	"ytv/internal/frame"
)

// Synthetic generates an animated test pattern entirely in memory.
// It produces frames indefinitely; the caller cancels ctx to stop.
//
// Pattern: a plasma-style RGB wave that scrolls over time, plus a
// moving bright horizontal bar — chosen because it exercises every
// colour channel and makes motion immediately obvious.
type Synthetic struct {
	width, height int
	tick          uint64 // incremented each NextFrame call
}

// NewSynthetic creates a Synthetic source for the given pixel dimensions.
// width and height should match the terminal's column/row count.
func NewSynthetic(width, height int) *Synthetic {
	return &Synthetic{width: width, height: height}
}

// NextFrame returns the next frame of the test pattern.
// It respects ctx cancellation: if ctx is done before the frame is built,
// it returns the context's error immediately.
//
// Frame generation is CPU-only and fast (a few µs for typical terminal sizes),
// so no goroutine / channel indirection is needed here in Phase 1.
func (s *Synthetic) NextFrame(ctx context.Context) (frame.Frame, error) {
	// Fast ctx check — avoids wasting CPU if we've already been cancelled.
	select {
	case <-ctx.Done():
		return frame.Frame{}, ctx.Err()
	default:
	}

	t := float64(s.tick) * 0.07 // time progression speed
	s.tick++

	pixels := make([]frame.Pixel, s.width*s.height)

	// Moving bright bar position (sweeps top to bottom).
	barRow := int(float64(s.height) * (0.5 + 0.5*math.Sin(t*0.4)))

	for y := 0; y < s.height; y++ {
		fy := float64(y) / float64(s.height)
		for x := 0; x < s.width; x++ {
			fx := float64(x) / float64(s.width)

			// Plasma base: sum of sine waves across x, y, and time.
			v1 := math.Sin(fx*6.0 + t)
			v2 := math.Sin(fy*6.0 - t*0.7)
			v3 := math.Sin((fx+fy)*4.0 + t*1.3)
			v4 := math.Sin(math.Sqrt(fx*fx+fy*fy)*8.0 - t)
			plasma := (v1 + v2 + v3 + v4) / 4.0 // range [-1, 1]

			r := uint8(clampf((math.Sin(plasma*math.Pi+t*0.5)+1)*0.5) * 200)
			g := uint8(clampf((math.Sin(plasma*math.Pi*1.3+t*0.3+1)+1)*0.5) * 200)
			b := uint8(clampf((math.Sin(plasma*math.Pi*0.7+t*0.8+2)+1)*0.5) * 200)

			// Bright horizontal scanning bar.
			dist := math.Abs(float64(y - barRow))
			if dist < 2 {
				intensity := uint8(clampf(1.0-dist/2.0) * 255)
				r = addSaturate(r, intensity)
				g = addSaturate(g, intensity)
				b = addSaturate(b, intensity)
			}

			pixels[y*s.width+x] = frame.Pixel{R: r, G: g, B: b}
		}
	}

	return frame.Frame{
		Width:  s.width,
		Height: s.height,
		Pixels: pixels,
	}, nil
}

// clampf clamps v to [0, 1].
func clampf(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// addSaturate adds delta to base, saturating at 255.
func addSaturate(base, delta uint8) uint8 {
	result := int(base) + int(delta)
	if result > 255 {
		return 255
	}
	return uint8(result)
}
