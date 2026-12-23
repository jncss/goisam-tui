package main

import (
	"errors"
	"io"
	"os"
	"runtime"
	"time"

	"golang.org/x/term"
)

const (
	escDelay   = 50 * time.Millisecond  // a lone ESC byte is the Escape key after this
	resizePoll = 200 * time.Millisecond // works everywhere, unlike SIGWINCH
	donePoll   = 10 * time.Millisecond  // how late the end of an operation can be noticed
)

// terminal reads keys and knows the size of the screen.
//
// It reads one byte at a time, and only while somebody waits for a key: what has
// not been read yet is left for the forms of ginput, which read by themselves.
type terminal struct {
	in     *os.File
	fd     int // of in
	out    io.Writer
	reopen func() (*os.File, error) // opens the same terminal again, see app.form
	w, h   int

	ready   func(fd int, timeout time.Duration) (ready, ok bool) // inputReady
	ch      chan readResult
	reading bool // a byte is being read in the background, only without ready
	restore func()
}

type readResult struct {
	b   byte
	err error
}

type eventKind int

const (
	evKey eventKind = iota
	evResize
	evDone
)

type event struct {
	kind eventKind
	key  string // see decodeKey
	err  error
}

func newTerminal() (*terminal, error) {
	return openTerminal(os.Stdin, os.Stdout, func() (*os.File, error) {
		if runtime.GOOS == "windows" {
			return os.OpenFile("CONIN$", os.O_RDWR, 0)
		}
		return os.OpenFile("/dev/tty", os.O_RDWR, 0)
	})
}

// openTerminal puts the terminal in raw mode and shows the alternate screen.
func openTerminal(in *os.File, out io.Writer, reopen func() (*os.File, error)) (*terminal, error) {
	fd := int(in.Fd())
	if f, ok := out.(*os.File); !term.IsTerminal(fd) || ok && !term.IsTerminal(int(f.Fd())) {
		return nil, errors.New(tr("this program needs a terminal"))
	}
	state, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	t := &terminal{in: in, fd: fd, out: out, reopen: reopen, w: 80, h: 24, ch: make(chan readResult, 1), ready: inputReady}
	t.sizeChanged()
	io.WriteString(out, "\033[?1049h\033[?25l")
	t.restore = func() {
		io.WriteString(out, "\033[0m\033[?25h\033[?1049l")
		term.Restore(fd, state) //nolint:errcheck
	}
	return t, nil
}

func (t *terminal) sizeChanged() bool {
	w, h, err := term.GetSize(t.fd)
	if err != nil { // Windows only knows the size of an output
		w, h, err = term.GetSize(int(os.Stdout.Fd()))
	}
	if err != nil || w <= 0 || h <= 0 || w == t.w && h == t.h {
		return false
	}
	t.w, t.h = w, h
	return true
}

// readByte waits for one byte, or until a timeout or done; then ok is false. If the
// system can tell when there is something to read, nothing is read before. If not,
// the read goes on for the next call.
func (t *terminal) readByte(timeout time.Duration, done <-chan struct{}) (r readResult, ok bool) {
	for deadline := time.Now().Add(timeout); !t.reading; {
		select {
		case <-done:
			return r, false
		default:
		}
		left := max(time.Until(deadline), 0)
		step := left
		if done != nil {
			step = min(left, donePoll)
		}
		ready, ok := t.ready(t.fd, step)
		if !ok {
			t.reading = true
			go func() { t.ch <- t.read() }()
			timeout = left
		} else if ready {
			return t.read(), true
		} else if step == left {
			return r, false
		}
	}
	select {
	case r = <-t.ch:
		t.reading = false
		return r, true
	case <-time.After(timeout):
	case <-done:
	}
	return r, false
}

// read reads one byte.
func (t *terminal) read() readResult {
	b := make([]byte, 1)
	n, err := t.in.Read(b)
	if n == 1 {
		err = nil
	} else if err == nil {
		err = io.EOF
	}
	return readResult{b[0], err}
}

// wait returns the next key, unless the size changes or done is closed first.
func (t *terminal) wait(done <-chan struct{}) event {
	var buf []byte
	for {
		if len(buf) == 0 && t.sizeChanged() {
			return event{kind: evResize}
		}
		delay := resizePoll
		if len(buf) > 0 {
			delay = escDelay
		}
		r, ok := t.readByte(delay, done)
		switch {
		case r.err != nil:
			return event{err: r.err}
		case ok:
			buf = append(buf, r.b)
			if key, complete := decodeKey(buf); complete {
				if key != "" {
					return event{key: key}
				}
				buf = nil // a key that is not used
			}
		case len(buf) > 0: // nothing else came
			lone := len(buf) == 1 && buf[0] == 27
			buf = nil
			if lone {
				return event{key: "esc"}
			}
		default:
			select {
			case <-done:
				return event{kind: evDone}
			default:
			}
		}
	}
}
