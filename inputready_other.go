//go:build !linux && !darwin && !netbsd && !openbsd

package main

import "time"

// inputReady is not available on the other systems. The console of Windows also
// tells about what is not a key.
func inputReady(int, time.Duration) (ready, ok bool) { return false, false }
