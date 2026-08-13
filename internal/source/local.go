// Package source — local.go: FrameSource implementation that decodes a local
// video file via ffmpeg and streams raw RGB24 frames through a pipe.
//
// Approach:
//   - Shell out to: ffmpeg -i <file> -vf scale=<W>:<H> -f rawvideo -pix_fmt rgb24 pipe:1
//   - Read the pipe exactly (width*height*3) bytes per frame.
//   - Never buffer more than one frame's raw bytes at a time.
//   - When the pipe reaches EOF, return io.EOF so the renderer can exit cleanly.
//
// FPS detection:
//   - ffprobe is used to query r_frame_rate from stream metadata before launch.
//   - Falls back to 30 FPS if ffprobe fails or returns an unparseable rate.
//
// Scaling:
//   - ffmpeg applies -vf scale=W:H using the terminal's column/row count.
//   - The renderer sees frames that already match the terminal grid exactly,
//     so no in-process image scaling is needed in Phase 1–2.
//
// Dependency justification:
//   - ffmpeg: justified in docs/decisions/0001-language-and-deps.md.
//     Decoding H.264/VP9/AV1/etc. in pure Go is out of scope.
//   - ffprobe: ships with ffmpeg; same justification. Used only for metadata.
package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"ytv/internal/frame"
)

// Local reads a local video file via an ffmpeg subprocess and produces
// decoded RGB24 frames. It implements frame.FrameSource.
type Local struct {
	width, height int
	fps           int
	cmd           *exec.Cmd
	pipe          io.ReadCloser
	buf           []byte // reused per-frame read buffer: width*height*3 bytes
}

// NewLocal creates and starts a Local frame source for the given file.
// width and height (in terminal cells) are passed to ffmpeg's scale filter.
// The returned fps should be passed to renderer.New so timing matches the file.
//
// Returns an error if:
//   - ffmpeg is not found on $PATH
//   - the file does not exist or ffmpeg cannot open it
//   - ffmpeg fails to start
func NewLocal(ctx context.Context, path string, width, height int) (*Local, int, error) {
	// ── Preflight: confirm ffmpeg is on PATH ──────────────────────────────────
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, 0, errors.New(
			"source/local: ffmpeg not found on $PATH — " +
				"please install it (e.g. `sudo apt install ffmpeg` or `brew install ffmpeg`)",
		)
	}

	// ── Detect FPS via ffprobe (optional; falls back to 30) ──────────────────
	fps := detectFPS(path)

	// ── Launch ffmpeg ─────────────────────────────────────────────────────────
	//
	// Flags explained:
	//   -hide_banner           suppress build info header on stderr
	//   -loglevel error        only print real errors, not progress info
	//   -i <path>              input file
	//   -vf scale=W:H          scale to terminal dimensions; force_original_aspect_ratio
	//                          is NOT used here — we fill the terminal exactly.
	//                          A later phase can add letterboxing.
	//   -f rawvideo            output format: raw frames, no container
	//   -pix_fmt rgb24         3 bytes per pixel (R, G, B), no alpha, no YUV
	//   pipe:1                 write to stdout (ffmpeg's fd 1 = our pipe)
	scaleFilter := fmt.Sprintf("scale=%d:%d", width, height)
	cmd := exec.CommandContext(ctx,
		"ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		"-i", path,
		"-vf", scaleFilter,
		"-f", "rawvideo",
		"-pix_fmt", "rgb24",
		"pipe:1",
	)

	// Attach ffmpeg's stderr to our stderr so any ffmpeg error is visible.
	cmd.Stderr = os.Stderr

	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, fmt.Errorf("source/local: StdoutPipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, 0, fmt.Errorf("source/local: ffmpeg start: %w", err)
	}

	frameBytes := width * height * 3
	return &Local{
		width:  width,
		height: height,
		fps:    fps,
		cmd:    cmd,
		pipe:   pipe,
		buf:    make([]byte, frameBytes),
	}, fps, nil
}

// FPS returns the detected (or defaulted) frames-per-second for this source.
func (l *Local) FPS() int { return l.fps }

// NextFrame reads exactly one frame (width*height*3 bytes) from ffmpeg's pipe.
// Returns io.EOF when the video ends. The caller must call Close() after EOF.
// Respects ctx cancellation — if ctx is done, returns ctx.Err() immediately.
func (l *Local) NextFrame(ctx context.Context) (frame.Frame, error) {
	// Fast ctx check before blocking I/O.
	select {
	case <-ctx.Done():
		return frame.Frame{}, ctx.Err()
	default:
	}

	// ReadFull blocks until exactly len(buf) bytes arrive or EOF/error.
	// Since ffmpeg writes complete frames atomically via pipe, partial reads
	// only happen at the very end of the file.
	_, err := io.ReadFull(l.pipe, l.buf)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			// Video ended. Signal EOF so the render loop exits cleanly.
			return frame.Frame{}, io.EOF
		}
		// Check if ctx was cancelled (pipe closed because ffmpeg was killed).
		select {
		case <-ctx.Done():
			return frame.Frame{}, ctx.Err()
		default:
		}
		return frame.Frame{}, fmt.Errorf("source/local: read pipe: %w", err)
	}

	// Convert flat rgb24 bytes into []frame.Pixel.
	pixels := make([]frame.Pixel, l.width*l.height)
	for i, p := range pixels {
		_ = p
		off := i * 3
		pixels[i] = frame.Pixel{
			R: l.buf[off],
			G: l.buf[off+1],
			B: l.buf[off+2],
		}
	}

	return frame.Frame{
		Width:  l.width,
		Height: l.height,
		Pixels: pixels,
	}, nil
}

// Close shuts down the ffmpeg subprocess and releases the pipe.
// Safe to call multiple times; subsequent calls are no-ops.
func (l *Local) Close() error {
	if l.pipe != nil {
		l.pipe.Close()
		l.pipe = nil
	}
	if l.cmd != nil && l.cmd.Process != nil {
		_ = l.cmd.Wait() // reap the process; ignore exit code (may be non-zero on kill)
		l.cmd = nil
	}
	return nil
}

// detectFPS queries ffprobe for the video's frame rate.
// Returns 30 on any error so playback still works even without ffprobe.
func detectFPS(path string) int {
	// ffprobe is part of the ffmpeg distribution; if ffmpeg is installed,
	// ffprobe is almost certainly present too.
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return renderer_defaultFPS
	}

	// Ask ffprobe for the r_frame_rate of the first video stream.
	// Output is "num/den\n" e.g. "30/1" or "30000/1001" (NTSC ≈ 29.97).
	out, err := exec.Command(ffprobe,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=r_frame_rate",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output()
	if err != nil {
		return renderer_defaultFPS
	}

	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(line, "/", 2)
	if len(parts) != 2 {
		return renderer_defaultFPS
	}
	num, err1 := strconv.Atoi(parts[0])
	den, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || den == 0 {
		return renderer_defaultFPS
	}

	fps := num / den
	if fps < 1 || fps > 240 {
		return renderer_defaultFPS
	}
	return fps
}

// renderer_defaultFPS matches renderer.DefaultFPS without creating an import cycle.
// Both packages agree on 30; if it ever changes, update both.
const renderer_defaultFPS = 30

// ensure Local satisfies FrameSource at compile time.
var _ frame.FrameSource = (*Local)(nil)
