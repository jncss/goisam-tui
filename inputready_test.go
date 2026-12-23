//go:build linux || darwin || netbsd || openbsd

package main

import (
	"os"
	"testing"
	"time"
)

func TestInputReady(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	term := &terminal{in: r, fd: int(r.Fd()), ch: make(chan readResult, 1), ready: inputReady}
	begin := time.Now()
	if _, ok := term.readByte(30*time.Millisecond, nil); ok || term.reading {
		t.Errorf("without any input: ok %v, reading %v", ok, term.reading)
	}
	if d := time.Since(begin); d < 25*time.Millisecond {
		t.Errorf("waited only %v", d)
	}
	done := make(chan struct{})
	time.AfterFunc(20*time.Millisecond, func() { close(done) })
	begin = time.Now()
	if _, ok := term.readByte(5*time.Second, done); ok || term.reading {
		t.Errorf("after done: ok %v, reading %v", ok, term.reading)
	}
	if d := time.Since(begin); d > 2*time.Second {
		t.Errorf("done was noticed after %v", d)
	}
	time.AfterFunc(20*time.Millisecond, func() { w.WriteString("xy") })
	for _, want := range "xy" {
		if r, ok := term.readByte(5*time.Second, nil); !ok || r.err != nil || r.b != byte(want) {
			t.Errorf("read %q, %v, %v, want %q", r.b, r.err, ok, want)
		}
	}
	w.Close()
	if r, ok := term.readByte(5*time.Second, nil); !ok || r.err == nil {
		t.Errorf("at the end: %v, %v", r.err, ok)
	}
	for _, fd := range []int{-1, 1 << 20} {
		if ready, ok := inputReady(fd, time.Millisecond); ready || ok {
			t.Errorf("descriptor %d: %v, %v", fd, ready, ok)
		}
	}
}
