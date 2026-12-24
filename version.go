package main

import (
	"cmp"
	"runtime/debug"
)

// versions returns the version of this program and that of the goisam that it uses.
// Go writes them in the program when it builds it: from the tag, or from the commit
// if there is none.
func versions() (mine, lib string) {
	mine, lib = "?", "?"
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return mine, lib
	}
	mine = cmp.Or(info.Main.Version, "(devel)")
	for _, d := range info.Deps {
		if d.Path == "github.com/jncss/goisam" {
			if d.Replace != nil { // a copy in this machine
				d = d.Replace
			}
			lib = cmp.Or(d.Version, d.Path)
		}
	}
	return mine, lib
}

func versionLine() string {
	mine, lib := versions()
	return "goisam-tui " + mine + "  ·  goisam " + lib
}
