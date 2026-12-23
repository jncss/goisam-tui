package main

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

type cell struct {
	text string // empty = the second half of a wide character
	st   style
}

// canvas is a screen being drawn. Whatever does not fit is cut.
type canvas struct {
	w, h  int
	lines [][]cell
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, lines: make([][]cell, h)}
	for i := range c.lines {
		c.lines[i] = make([]cell, w)
		c.fill(i, 0)
	}
	return c
}

// fill makes a whole row blank, with a style.
func (c *canvas) fill(row int, st style) {
	if row < 0 || row >= c.h {
		return
	}
	for i := range c.lines[row] {
		c.lines[row][i] = cell{" ", st}
	}
}

// put writes text from a position and returns the column after it. Control
// characters are left out: nothing in a database can send commands to the
// terminal.
func (c *canvas) put(row, col int, st style, text string) int {
	if row < 0 || row >= c.h {
		return col
	}
	for _, r := range text {
		n := runeWidth(r)
		switch {
		case unicode.IsControl(r):
			continue
		case n == 0: // it is drawn over the previous one
			if col > 0 && col <= c.w && c.lines[row][col-1].text != "" {
				c.lines[row][col-1].text += string(r)
			}
			continue
		case col+n > c.w:
			return c.w
		}
		c.lines[row][col] = cell{string(r), st}
		if n == 2 {
			c.lines[row][col+1] = cell{"", st}
		}
		col += n
	}
	return col
}

// restyle changes the style of some columns of a row, and not their text.
func (c *canvas) restyle(row, from, to int, st style) {
	if row < 0 || row >= c.h {
		return
	}
	for i := max(0, from); i < min(to, c.w); i++ {
		c.lines[row][i].st = st
	}
}

// box draws a frame with a title. Its inside is not changed.
func (c *canvas) box(row, col, h, w int, title string) {
	line := strings.Repeat("─", max(0, w-2))
	c.put(row, col, frame, "╭"+line+"╮")
	for i := 1; i < h-1; i++ {
		c.put(row+i, col, frame, "│")
		c.put(row+i, col+w-1, frame, "│")
	}
	c.put(row+h-1, col, frame, "╰"+line+"╯")
	if title != "" {
		c.put(row, col+2, heading, " "+shorten(title, w-6)+" ")
	}
}

// flush sends to the terminal the rows that are not as in prev (nil = all).
func (c *canvas) flush(w io.Writer, prev *canvas) {
	var b strings.Builder
	if prev == nil || prev.w != c.w || prev.h != c.h {
		prev = nil
		b.WriteString("\033[0m\033[2J")
	}
	for i, line := range c.lines {
		if prev != nil && equalCells(line, prev.lines[i]) {
			continue
		}
		end := len(line)
		for end > 0 && line[end-1] == (cell{" ", 0}) {
			end--
		}
		// Erase first: after the last column it would erase its character.
		fmt.Fprintf(&b, "\033[%d;1H\033[0m\033[K", i+1)
		st := style(0)
		for _, cl := range line[:end] {
			if cl.st != st {
				b.WriteString(cl.st.sgr())
				st = cl.st
			}
			b.WriteString(cl.text)
		}
		if st != 0 {
			b.WriteString("\033[0m")
		}
	}
	if b.Len() > 0 {
		io.WriteString(w, b.String())
	}
}

func equalCells(a, b []cell) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// runeWidth returns how many columns a character takes up.
func runeWidth(r rune) int {
	switch {
	case r < 0x300:
		return 1
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	}
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

func textWidth(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

// shorten cuts s to n columns, with … at the end if something is missing.
func shorten(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n || textWidth(s) <= n {
		return s
	}
	w := 0
	for i, r := range s {
		if w += runeWidth(r); w > n-1 {
			return s[:i] + "…"
		}
	}
	return s
}

// pad fills s with spaces up to n columns.
func pad(s string, n int, right bool) string {
	space := strings.Repeat(" ", max(0, n-textWidth(s)))
	if right {
		return space + s
	}
	return s + space
}

// wrap splits s into lines of at most n columns.
func wrap(s string, n int) []string {
	var lines []string
	start, w := 0, 0
	for i, r := range s {
		rw := runeWidth(r)
		if w+rw > n && w > 0 {
			lines = append(lines, s[start:i])
			start, w = i, 0
		}
		w += rw
	}
	return append(lines, s[start:])
}

// wrapWords is like wrap, but it splits at the spaces if it can.
func wrapWords(s string, n int) []string {
	var lines []string
	for {
		first := wrap(s, n)[0]
		if first == s {
			return append(lines, s)
		}
		if i := strings.LastIndex(first, " "); i > n/2 {
			first = first[:i+1]
		}
		lines = append(lines, first)
		s = s[len(first):]
	}
}
