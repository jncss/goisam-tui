package main

import (
	"syscall"
	"time"
	"unsafe"
)

// inputReady waits until there is something to read in fd, without reading it, and
// tells whether there is before the timeout. If that cannot be known, ok is false.
func inputReady(fd int, timeout time.Duration) (ready, ok bool) {
	for deadline := time.Now().Add(timeout); ; {
		var set syscall.FdSet
		bits := int(unsafe.Sizeof(set.Bits[0])) * 8
		if fd < 0 || fd >= len(set.Bits)*bits {
			return false, false
		}
		set.Bits[fd/bits] |= 1 << (fd % bits)
		tv := syscall.NsecToTimeval(int64(max(time.Until(deadline), 0)))
		n, err := syscall.Select(fd+1, &set, nil, nil, &tv)
		if err != syscall.EINTR {
			return n > 0, err == nil
		}
	}
}
