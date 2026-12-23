package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// session is the application running on a pseudo-terminal, with a small
// terminal emulator that shows what the user would see.
type session struct {
	t        *testing.T
	keyboard *os.File
	done     chan error

	mu       sync.Mutex
	rows     [][]rune
	row, col int
	pending  []byte
	writes   int
}

func ioctl(t *testing.T, f *os.File, req uintptr, arg unsafe.Pointer) {
	t.Helper()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); errno != 0 {
		t.Fatalf("pty ioctl: %v", errno)
	}
}

// start runs the application on a screen of 100 columns and 24 rows. However slow
// the machine is, it never tells that it is busy: a form would then ask for a key
// first, which the tests do not expect. TestBusy and the next one check that.
func start(t *testing.T, a *app, path string) *session {
	t.Helper()
	a.busyDelay = time.Hour
	return startFunc(t, a, func() error { return a.run(path) })
}

// startFunc is like start, but runs only a part of the application.
func startFunc(t *testing.T, a *app, run func() error) *session {
	t.Helper()
	keyboard, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		if os.Getenv("CI") != "" { // skipping would hide that nothing was tested
			t.Fatalf("no pseudo-terminal available: %v", err)
		}
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	t.Cleanup(func() { keyboard.Close() })
	var unlock, num int32
	ioctl(t, keyboard, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	ioctl(t, keyboard, syscall.TIOCGPTN, unsafe.Pointer(&num))
	open := func() (*os.File, error) {
		return os.OpenFile(fmt.Sprintf("/dev/pts/%d", num), os.O_RDWR|syscall.O_NOCTTY, 0)
	}
	s := &session{t: t, keyboard: keyboard, done: make(chan error, 1)}
	s.resize(100, 24)
	tty, err := open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tty.Close() })
	if a.t, err = openTerminal(tty, s, open); err != nil {
		t.Fatal(err)
	}
	go func() { s.done <- run() }()
	return s
}

func (s *session) resize(cols, rows int) {
	s.t.Helper()
	size := [4]uint16{uint16(rows), uint16(cols)}
	ioctl(s.t, s.keyboard, syscall.TIOCSWINSZ, unsafe.Pointer(&size))
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.rows) < rows {
		s.rows = append(s.rows, nil)
	}
	s.rows = s.rows[:rows]
	s.row = min(s.row, rows-1)
}

// Write is what the terminal does with the output of the application.
func (s *session) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes++
	rs := []rune(string(p))
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; r {
		case '\r':
			s.col = 0
		case '\n':
			if s.row++; s.row == len(s.rows) {
				s.rows = append(s.rows[1:], nil)
				s.row--
			}
		case 27:
			i += 2 // ESC [
			begin := i
			for rs[i] < 0x40 || rs[i] > 0x7e {
				i++
			}
			var a, b int
			n, _ := fmt.Sscanf(string(rs[begin:i]), "%d;%d", &a, &b)
			a, b = max(a, 1), max(b, 1)
			switch rs[i] {
			case 'A':
				s.row = max(0, s.row-a)
			case 'B':
				s.row = min(len(s.rows)-1, s.row+a)
			case 'C':
				s.col += a
			case 'H':
				s.row, s.col = min(len(s.rows), a)-1, b-1
			case 'K':
				s.cut(s.row)
			case 'J':
				if n > 0 && a == 2 {
					clear(s.rows)
					break
				}
				s.cut(s.row)
				clear(s.rows[s.row+1:])
			case 'm', 'h', 'l':
			default:
				s.t.Errorf("unsupported sequence %q", string(rs[begin:i+1]))
			}
		default:
			if r < ' ' {
				s.t.Errorf("control character %q sent to the terminal", r)
			}
			for len(s.rows[s.row]) <= s.col {
				s.rows[s.row] = append(s.rows[s.row], ' ')
			}
			s.rows[s.row][s.col] = r
			s.col++
		}
	}
	return len(p), nil
}

func (s *session) cut(row int) {
	s.rows[row] = s.rows[row][:min(len(s.rows[row]), s.col)]
}

func (s *session) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var lines []string
	for _, r := range s.rows {
		lines = append(lines, strings.TrimRight(string(r), " "))
	}
	return strings.Join(lines, "\n")
}

// see waits until the screen has all the texts. One that starts with ! must not
// be there.
func (s *session) see(texts ...string) {
	s.t.Helper()
	missing := ""
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		scr := s.screen()
		missing = ""
		for _, x := range texts {
			if no, ok := strings.CutPrefix(x, "!"); ok == strings.Contains(scr, map[bool]string{true: no, false: x}[ok]) {
				missing = x
			}
		}
		if missing == "" {
			return
		}
	}
	s.t.Fatalf("%q not seen in\n%s", missing, s.screen())
}

// press sends each key when the application has answered to the previous one.
func (s *session) press(keys ...string) {
	s.t.Helper()
	for _, k := range keys {
		if name, ok := map[string]string{"enter": "\r", "esc": "\x1b", "down": "\x1b[B", "up": "\x1b[A", "right": "\x1b[C", "left": "\x1b[D",
			"end": "\x1b[F", "home": "\x1b[H", "tab": "\t", "ctrl-c": "\x03", "ctrl-s": "\x13", "ctrl-u": "\x15", "f5": "\x1b[15~"}[k]; ok {
			k = name
		}
		s.mu.Lock()
		before := s.writes
		s.mu.Unlock()
		if _, err := s.keyboard.WriteString(k); err != nil {
			s.t.Fatal(err)
		}
		// Some keys change nothing.
		for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
			s.mu.Lock()
			now := s.writes
			s.mu.Unlock()
			if now != before {
				break
			}
		}
		time.Sleep(3 * time.Millisecond)
	}
}

// quit leaves the application and checks that it ends well.
func (s *session) quit() {
	s.t.Helper()
	s.press("q")
	s.ended()
}

func (s *session) ended() {
	s.t.Helper()
	select {
	case err := <-s.done:
		if err != nil {
			s.t.Fatalf("the application ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		s.t.Fatalf("the application did not end:\n%s", s.screen())
	}
}
