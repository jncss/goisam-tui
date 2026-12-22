package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// sequences are the keys that terminals send as ESC and something else.
var sequences = map[string]string{
	"[A": "up", "[B": "down", "[C": "right", "[D": "left",
	"OA": "up", "OB": "down", "OC": "right", "OD": "left",
	"[H": "home", "[F": "end", "OH": "home", "OF": "end",
	"[1~": "home", "[4~": "end", "[7~": "home", "[8~": "end",
	"[2~": "ins", "[3~": "del", "[5~": "pgup", "[6~": "pgdn",
	"[Z": "backtab", "OP": "f1", "[11~": "f1", "[[A": "f1",
	"[15~": "f5", "[[E": "f5",
}

// decodeKey returns the name of the key that sends b: a character, or a name of
// more than one letter. complete is false if more bytes are needed. A key
// without a name here is complete and has an empty name.
func decodeKey(b []byte) (key string, complete bool) {
	if b[0] != 27 {
		if !utf8.FullRune(b) {
			return "", false
		}
		r, _ := utf8.DecodeRune(b)
		switch {
		case r == '\r' || r == '\n':
			return "enter", true
		case r == '\t':
			return "tab", true
		case r == 127 || r == 8:
			return "backspace", true
		case r == 3:
			return "esc", true // Ctrl-C also goes back, as in the forms
		case r == utf8.RuneError || unicode.IsControl(r):
			return "", true
		}
		return string(r), true
	}
	if len(b) == 1 {
		return "", false // Escape, or the beginning of a sequence
	}
	seq := string(b[1:])
	switch {
	case seq == "[" || seq == "O" || seq == "[[":
		return "", false
	case strings.HasPrefix(seq, "[["), seq[0] == 'O':
		return sequences[seq], true
	case seq[0] == '[':
		if last := seq[len(seq)-1]; last < 0x40 || last > 0x7e {
			return "", len(seq) > 20
		}
		return sequences[seq], true
	}
	return "", utf8.FullRune(b[1:]) // Alt and a key
}
