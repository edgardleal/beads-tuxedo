// Package term runs a program in a PTY and emulates its terminal, so its
// screen can be drawn inside a pane.
package term

import (
	"errors"
	"image/color"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/creack/pty"
)

// Terminal is a program running in its own emulated terminal. It is safe for
// concurrent use.
type Terminal struct {
	cmd   *exec.Cmd
	pty   *os.File
	dirty chan struct{}
	done  chan struct{}

	mu     sync.Mutex // guards emu, scroll and code
	emu    *cvt.Emulator
	scroll int // lines scrolled back from the live screen
	code   int

	inMu   sync.Mutex // guards input and closed
	inCond *sync.Cond
	input  []byte
	closed bool
}

// Start runs cmd in a terminal of the given size.
func Start(cmd *exec.Cmd, w, h int, background color.Color) (*Terminal, error) {
	w, h = max(w, 2), max(h, 2)
	env := cmd.Env
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")

	t := &Terminal{
		cmd:   cmd,
		dirty: make(chan struct{}, 1),
		done:  make(chan struct{}),
		emu:   cvt.NewEmulator(w, h),
	}
	t.inCond = sync.NewCond(&t.inMu)
	if background != nil {
		t.emu.SetDefaultBackgroundColor(background)
	}
	f, err := pty.StartWithSize(cmd, size(w, h))
	if err != nil {
		return nil, err
	}
	t.pty = f
	go t.readOutput()
	go t.queueInput()
	go t.writeInput()
	return t, nil
}

func size(w, h int) *pty.Winsize { return &pty.Winsize{Cols: uint16(w), Rows: uint16(h)} }

// Dirty receives a value when the screen changed since the last receive.
func (t *Terminal) Dirty() <-chan struct{} { return t.dirty }

// Done is closed when the program has exited.
func (t *Terminal) Done() <-chan struct{} { return t.done }

// Running reports whether the program is still alive.
func (t *Terminal) Running() bool {
	select {
	case <-t.done:
		return false
	default:
		return true
	}
}

// ExitCode is the program's exit code, or -1 if a signal ended it.
func (t *Terminal) ExitCode() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.code
}

func (t *Terminal) readOutput() {
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		buf := make([]byte, 32<<10)
		for {
			n, err := t.pty.Read(buf)
			if n > 0 {
				t.mu.Lock()
				before := t.emu.ScrollbackLen()
				_, _ = t.emu.Write(buf[:n])
				if t.scroll > 0 { // keep the text being read in place
					t.scroll = min(t.scroll+t.emu.ScrollbackLen()-before, t.emu.ScrollbackLen())
				}
				t.mu.Unlock()
				t.notify()
			}
			if err != nil {
				return
			}
		}
	}()

	err := t.cmd.Wait()
	// A background child may keep the PTY open, so don't wait forever.
	select {
	case <-drained:
	case <-time.After(500 * time.Millisecond):
	}
	t.mu.Lock()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		t.code = exit.ExitCode()
	}
	_ = t.emu.Close()
	t.mu.Unlock()

	t.inMu.Lock()
	t.closed = true
	t.inCond.Broadcast()
	t.inMu.Unlock()
	_ = t.pty.Close()
	close(t.done)
	t.notify()
}

func (t *Terminal) notify() {
	select {
	case t.dirty <- struct{}{}:
	default:
	}
}

// queueInput drains the emulator's input pipe into memory. The pipe is
// unbuffered: without this, a program that stops reading would block the UI,
// and a reply to a terminal query would deadlock the emulator.
func (t *Terminal) queueInput() {
	buf := make([]byte, 4096)
	for {
		n, err := t.emu.Read(buf)
		if n > 0 {
			t.inMu.Lock()
			t.input = append(t.input, buf[:n]...)
			t.inCond.Signal()
			t.inMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (t *Terminal) writeInput() {
	for {
		t.inMu.Lock()
		for len(t.input) == 0 && !t.closed {
			t.inCond.Wait()
		}
		if t.closed {
			t.inMu.Unlock()
			return
		}
		p := t.input
		t.input = nil
		t.inMu.Unlock()
		if _, err := t.pty.Write(p); err != nil {
			return
		}
	}
}

// send runs f, which writes input, and returns to the live screen.
func (t *Terminal) send(f func()) {
	if !t.Running() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scroll = 0
	f()
}

// Key forwards a key press.
func (t *Terminal) Key(k uv.Key) {
	// Lock-key modifiers would keep the emulator from recognizing the key.
	k.Mod &= uv.ModShift | uv.ModAlt | uv.ModCtrl | uv.ModMeta
	k.IsRepeat = false
	t.send(func() { t.emu.SendKey(uv.KeyPressEvent(k)) })
}

// Paste forwards pasted text.
func (t *Terminal) Paste(s string) { t.send(func() { t.emu.Paste(s) }) }

// Mouse forwards a mouse event; it is dropped unless the program asked for it.
func (t *Terminal) Mouse(m uv.MouseEvent) {
	if !t.Running() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.SendMouse(m)
}

// Focus tells the program whether its terminal has the focus.
func (t *Terminal) Focus(on bool) {
	if !t.Running() {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if on {
		t.emu.Focus()
	} else {
		t.emu.Blur()
	}
}

// AltScreen reports whether the program is in full-screen mode, where it does
// its own scrolling.
func (t *Terminal) AltScreen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.IsAltScreen()
}

// Scroll moves the view n lines back in history; negative goes forward.
func (t *Terminal) Scroll(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scroll = max(0, min(t.scroll+n, t.emu.ScrollbackLen()))
}

// Resize changes the terminal size.
func (t *Terminal) Resize(w, h int) {
	w, h = max(w, 2), max(h, 2)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.emu.Width() == w && t.emu.Height() == h {
		return
	}
	t.emu.Resize(w, h)
	if t.Running() {
		_ = pty.Setsize(t.pty, size(w, h))
	}
}

// Lines returns the visible rows, styled with ANSI sequences.
func (t *Terminal) Lines() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	live := strings.Split(t.emu.Render(), "\n")
	if t.scroll == 0 || t.emu.IsAltScreen() {
		return live
	}
	h, w, total := t.emu.Height(), t.emu.Width(), t.emu.ScrollbackLen()
	t.scroll = min(t.scroll, total)
	lines := make([]string, 0, h)
	for y := total - t.scroll; y < total && len(lines) < h; y++ {
		row := make(uv.Line, 0, w)
		for x := range w {
			c := t.emu.ScrollbackCellAt(x, y)
			if c == nil {
				break
			}
			row = append(row, *c)
		}
		lines = append(lines, row.Render())
	}
	return append(lines, live[:min(len(live), h-len(lines))]...)
}

// Scrolled returns how many lines the view is scrolled back.
func (t *Terminal) Scrolled() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.scroll
}

// Cursor returns the cursor cell and whether it should be drawn.
func (t *Terminal) Cursor() (x, y int, visible bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.emu.CursorPosition()
	return p.X, p.Y, !t.emu.CursorHidden() && t.scroll == 0
}

// Close ends the program and everything in its process group, politely at
// first, and waits for it.
func (t *Terminal) Close() {
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM, syscall.SIGKILL} {
		if !t.Running() {
			return
		}
		// pty.Start made the program a session leader, so -pid is its group.
		_ = syscall.Kill(-t.cmd.Process.Pid, sig)
		select {
		case <-t.done:
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
}
