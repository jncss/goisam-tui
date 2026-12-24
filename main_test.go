package main

import (
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	mine, lib := versions()
	if mine == "" || !strings.HasPrefix(lib, "v") && !strings.HasPrefix(lib, ".") && !strings.HasPrefix(lib, "/") { // or a copy in this machine
		t.Errorf("versions %q, %q", mine, lib)
	}
	var out, errOut strings.Builder
	if code := run([]string{"-version"}, &out, &errOut); code != 0 || out.String() != versionLine()+"\n" || errOut.Len() > 0 {
		t.Errorf("-version: %d, %q, %q", code, out.String(), errOut.String())
	}
}
