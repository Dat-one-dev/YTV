// Package terminal manages terminal lifecycle: raw mode, alternate screen,
// cursor visibility, and most importantly — guaranteed state restoration on
// exit, panic, or signal.
//
// Raw mode note: golang.org/x/term's MakeRaw clears the ISIG termios flag,
// which means the kernel no longer translates Ctrl+C into SIGINT. Callers
// MUST read raw stdin bytes and detect 0x03 (ETX) themselves to implement
// keyboard interrupts. See InputReader().
//
// Usage:
//
//	t, err := terminal.Setup()
//	if err != nil { ... }
//	defer t.Restore() // always call, even on panic
package terminal

import (
	"fmt"
	"os"

	"golang.org/x/term"
)

// Terminal holds the saved original state so it can be fully restored.
type Terminal struct {
	fd       int
	oldState *term.State
}

// Setup switches stdin/stdout to raw mode, enables the alternate screen
// buffer, and hides the cursor. Returns a Terminal whose Restore method
// must be called (via defer) to undo all of these changes.
func Setup() (*Terminal, error) {
	fd := int(os.Stdin.Fd())

	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return nil, fmt.Errorf("terminal: MakeRaw: %w", err)
	}

	t := &Terminal{fd: fd, oldState: oldState}

	// Enable alternate screen buffer (keeps user's scrollback intact).
	fmt.Fprint(os.Stdout, "\033[?1049h")
	// Hide cursor (avoids cursor flicker during frame rendering).
	fmt.Fprint(os.Stdout, "\033[?25l")
	// Move to top-left.
	fmt.Fprint(os.Stdout, "\033[H")

	return t, nil
}

// Restore unconditionally returns the terminal to its original state.
// It is safe to call multiple times; subsequent calls are no-ops.
// This must be called from a deferred function so it runs even on panic.
func (t *Terminal) Restore() {
	if t == nil || t.oldState == nil {
		return
	}
	// Restore cursor visibility.
	fmt.Fprint(os.Stdout, "\033[?25h")
	// Leave alternate screen buffer (restores user's original shell view).
	fmt.Fprint(os.Stdout, "\033[?1049l")
	// Reset all ANSI attributes.
	fmt.Fprint(os.Stdout, "\033[0m")

	// Restore raw-mode state (re-enables echo, line discipline, etc.).
	_ = term.Restore(t.fd, t.oldState)

	// Mark as restored so double-call is harmless.
	t.oldState = nil
}

// Size returns the current terminal dimensions in columns and rows.
// Falls back to 80×24 if the query fails (e.g. when not a real tty).
func (t *Terminal) Size() (cols, rows int) {
	cols, rows, err := term.GetSize(t.fd)
	if err != nil || cols == 0 || rows == 0 {
		return 80, 24
	}
	return cols, rows
}

// InputReader returns os.Stdin for raw byte reading.
//
// Because MakeRaw clears ISIG, Ctrl+C does NOT generate SIGINT — it arrives
// as byte 0x03 on stdin. Callers must read this reader in a goroutine and
// call cancel() when they see 0x03 (Ctrl+C) or 0x1b (Escape).
func (t *Terminal) InputReader() *os.File {
	return os.Stdin
}
