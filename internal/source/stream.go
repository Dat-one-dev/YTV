// Package source — stream.go: FrameSource implementation for URL-based video
// streaming. Resolves the playable media URL via yt-dlp, then pipes it into
// ffmpeg for decoding — identical decode/render path as local.go (Phase 2).
//
// Pipeline for a URL:
//
//	yt-dlp -g <url>  →  direct media URL (video stream only, line 1)
//	ffmpeg -i <media-url> -vf scale=W:H -f rawvideo -pix_fmt rgb24 pipe:1
//	YTV reads rgb24 pipe frame-by-frame, same as Local source
//
// YTV never fetches any media bytes itself — ffmpeg does all HTTP transport.
// This means no custom buffer, no accumulation to disk, no partial downloads
// persisted anywhere. Complies with AGENTS.md rules 4 (bounded storage) and
// 5 (no full-video-in-memory).
//
// yt-dlp dependency justification:
//   - Resolving YouTube (and other sites') signed, expiring media URLs
//     requires reverse-engineering each site's proprietary auth flow.
//     yt-dlp maintains this for hundreds of sites. Reimplementing even
//     one site's extraction in Go is out of scope for this project.
//   - Usage here: -g flag only (URL extraction), never download/save.
//
// FPS: ffprobe is attempted against the resolved URL. For live streams or
// when ffprobe is slow/unreliable on HTTP sources, we fall back to 30 FPS.
// This is a known limitation, noted below.
package source

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"ytv/internal/frame"
)

// Stream resolves a URL via yt-dlp and decodes it via ffmpeg.
// It wraps a *Local internally — the decode/read/close logic is identical.
// The only difference is the setup phase (URL resolution).
type Stream struct {
	inner *Local // reuses all of Local's NextFrame / Close logic
}

// NewStream creates and starts a Stream source for the given URL.
// width and height (terminal cells) are passed to ffmpeg's scale filter.
// Returns the detected fps (or DefaultFPS) alongside the source.
//
// Errors returned here have already been formatted as user-readable messages
// (no raw exec errors leak to the user). Terminal is still in raw mode when
// this returns an error — the caller must call Restore before printing.
//
// No artificial deadline on yt-dlp resolution. yt-dlp applies its own
// retry/socket-timeout policy and exits on its own when it cannot resolve;
// an extra deadline here only caused exec.CommandContext to SIGKILL the
// process on slow resolutions (flaky DNS, YouTube without cookies), which
// surfaced to the user as the unhelpful error "signal: killed".
func NewStream(ctx context.Context, url string, width, height int) (*Stream, int, error) {
	// ── Preflight ─────────────────────────────────────────────────────────────
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return nil, 0, errors.New(
			"source/stream: yt-dlp not found on $PATH — " +
				"please install it: https://github.com/yt-dlp/yt-dlp#installation\n" +
				"  Ubuntu/Debian:  sudo apt install yt-dlp\n" +
				"  macOS (brew):   brew install yt-dlp\n" +
				"  pip:            pip install yt-dlp",
		)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, 0, errors.New(
			"source/stream: ffmpeg not found on $PATH — " +
				"please install it (e.g. `sudo apt install ffmpeg` or `brew install ffmpeg`)",
		)
	}

	// ── Resolve direct media URL via yt-dlp ───────────────────────────────────
	//
	// yt-dlp -g prints one URL per line. For split video+audio streams
	// (e.g. YouTube DASH), it prints:
	//   line 1 → video stream URL
	//   line 2 → audio stream URL
	// We take line 1 (video only). Audio is Phase 5.
	//
	// We run yt-dlp with the playback context only. Ctrl+C still interrupts
	// it (killing the subprocess), but there is no independent deadline that
	// can kill it while it is legitimately making progress.
	ytdlpCmd := exec.CommandContext(ctx, "yt-dlp", "-g", url)
	var stdout, stderr bytes.Buffer
	ytdlpCmd.Stdout = &stdout
	ytdlpCmd.Stderr = &stderr

	if err := ytdlpCmd.Run(); err != nil {
		// If the playback context was cancelled (user pressed Ctrl+C while
		// yt-dlp was still resolving), that's a normal shutdown — not a
		// resolution failure. Propagate the context error so the caller can
		// exit cleanly instead of printing a misleading error message.
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		// Surface yt-dlp's own error message — it's usually descriptive
		// ("Video unavailable", "Sign in to confirm your age", etc.)
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return nil, 0, fmt.Errorf("source/stream: yt-dlp failed to resolve URL:\n  %s", errMsg)
	}

	// Parse output: one URL per line, first line is the video stream.
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return nil, 0, fmt.Errorf(
			"source/stream: yt-dlp returned no URLs for %q — "+
				"is the URL valid and publicly accessible?", url)
	}
	mediaURL := strings.TrimSpace(lines[0])

	// ── Detect FPS (best-effort, falls back to 30) ────────────────────────────
	//
	// Known limitation: ffprobe on a live HTTP stream URL can be slow (it
	// must open the connection, download container headers, and probe).
	// We time-box it to 5s. If it times out, we use 30 FPS and continue.
	// This is acceptable for the demo; a later phase can improve it.
	fps := detectFPSFromURL(mediaURL)

	// ── Launch ffmpeg against the resolved URL ────────────────────────────────
	//
	// ffmpeg reads the HTTP stream itself — YTV does zero HTTP I/O.
	// Flags are identical to local.go except -i takes a URL not a file path.
	// reconnect flags help with transient network hiccups during playback;
	// they don't accumulate data to disk.
	scaleFilter := fmt.Sprintf("scale=%d:%d", width, height)
	cmd := exec.CommandContext(ctx,
		"ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		// Reconnect on network error (streams can have brief interruptions).
		"-reconnect", "1",
		"-reconnect_streamed", "1",
		"-reconnect_delay_max", "5",
		"-i", mediaURL,
		"-vf", scaleFilter,
		"-f", "rawvideo",
		"-pix_fmt", "rgb24",
		"pipe:1",
	)
	cmd.Stderr = os.Stderr

	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, 0, fmt.Errorf("source/stream: StdoutPipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, 0, fmt.Errorf("source/stream: ffmpeg start: %w", err)
	}

	frameBytes := width * height * 3
	inner := &Local{
		width:  width,
		height: height,
		fps:    fps,
		cmd:    cmd,
		pipe:   pipe,
		buf:    make([]byte, frameBytes),
	}

	return &Stream{inner: inner}, fps, nil
}

// NextFrame delegates entirely to the wrapped Local source.
// The renderer calls this — it cannot tell it's dealing with a stream.
func (s *Stream) NextFrame(ctx context.Context) (frame.Frame, error) {
	return s.inner.NextFrame(ctx)
}

// Close shuts down ffmpeg and releases the pipe.
// Safe to call multiple times.
func (s *Stream) Close() error {
	return s.inner.Close()
}

// ensure Stream satisfies FrameSource at compile time.
var _ frame.FrameSource = (*Stream)(nil)

// detectFPSFromURL tries ffprobe against a remote URL with a 5s timeout.
// Returns renderer_defaultFPS (30) on any failure — safe fallback.
//
// Known limitation: ffprobe must open the HTTP connection and probe container
// headers. On slow connections or live-stream URLs this can be unreliable.
// For the demo this is acceptable; a later phase can improve it.
func detectFPSFromURL(mediaURL string) int {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return renderer_defaultFPS
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffprobe,
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=r_frame_rate",
		"-of", "default=noprint_wrappers=1:nokey=1",
		mediaURL,
	)
	out, err := cmd.Output()
	if err != nil {
		return renderer_defaultFPS
	}

	line := strings.TrimSpace(string(out))
	parts := strings.SplitN(line, "/", 2)
	if len(parts) != 2 {
		return renderer_defaultFPS
	}

	num, den := 0, 0
	_, err1 := fmt.Sscanf(parts[0], "%d", &num)
	_, err2 := fmt.Sscanf(parts[1], "%d", &den)
	if err1 != nil || err2 != nil || den == 0 {
		return renderer_defaultFPS
	}

	fps := num / den
	if fps < 1 || fps > 240 {
		return renderer_defaultFPS
	}
	return fps
}
