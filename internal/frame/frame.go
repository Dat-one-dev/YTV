// Package frame defines the core Frame type and the FrameSource interface.
// All frame producers (synthetic, file, network) must implement FrameSource.
// The renderer depends only on this package, never on a concrete source.
package frame

import "context"

// Frame is a single decoded video frame: a 2-D grid of RGB pixels.
// Width and Height are in pixels (terminal cells, after downscaling).
// Pixels is row-major: Pixels[y*Width+x] is the pixel at column x, row y.
type Frame struct {
	Width  int
	Height int
	Pixels []Pixel
}

// Pixel holds an 8-bit-per-channel RGB colour.
type Pixel struct {
	R, G, B uint8
}

// FrameSource is the interface every frame producer must implement.
// NextFrame blocks until the next frame is ready or ctx is cancelled.
// It returns io.EOF when the source is exhausted (finite sources only).
// Synthetic and streaming sources may run indefinitely.
type FrameSource interface {
	NextFrame(ctx context.Context) (Frame, error)
}
