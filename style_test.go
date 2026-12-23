package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestEnvironmentColors(t *testing.T) {
	for _, x := range []struct {
		env  map[string]string
		want colorMode
	}{
		{map[string]string{"TERM": "xterm-256color"}, manyColors},
		{map[string]string{"TERM": "xterm-direct"}, manyColors},
		{map[string]string{"TERM": "xterm"}, basicColors},
		{map[string]string{"TERM": "linux"}, basicColors},
		{map[string]string{"TERM": "alacritty", "COLORTERM": "truecolor"}, manyColors},
		{map[string]string{"WT_SESSION": "x"}, manyColors}, // Windows Terminal
		{map[string]string{}, basicColors},
		{map[string]string{"TERM": "dumb"}, noColors},
		{map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "NO_COLOR": "1"}, noColors},
		{map[string]string{"TERM": "xterm-256color", "NO_COLOR": ""}, manyColors},
	} {
		if got := environmentColors(func(k string) string { return x.env[k] }); got != x.want {
			t.Errorf("%v: %v, want %v", x.env, got, x.want)
		}
	}
}

// What is selected has to be seen in any terminal, and NO_COLOR has to leave none.
func TestLooks(t *testing.T) {
	attributes := regexp.MustCompile(`^[1247](;[1247])*$`)
	for s, look := range looks {
		if look[noColors] != "" && !attributes.MatchString(look[noColors]) {
			t.Errorf("style %d has a colour without colours: %q", s, look[noColors])
		}
		if (look[basicColors] == "") != (look[manyColors] == "") {
			t.Errorf("style %d is missing in one of the modes: %q", s, look)
		}
	}
	for mode := noColors; mode <= manyColors; mode++ {
		seen := map[string]bool{}
		for _, s := range []style{normal, selected, selectedCell} {
			if seen[looks[s][mode]] {
				t.Errorf("style %d looks like another one in the mode %d", s, mode)
			}
			seen[looks[s][mode]] = true
		}
	}
}

func rowText(c *canvas, row int) string {
	var b strings.Builder
	for _, cl := range c.lines[row] {
		b.WriteString(cl.text)
	}
	return strings.TrimRight(b.String(), " ")
}

func TestDrawMenu(t *testing.T) {
	items := []menuItem{{label: "One", detail: "the first"}, {label: "Second"}, {label: "Three", writes: true}}
	for _, x := range []struct {
		w, h, from, to int
		rows           []string
	}{
		{40, 8, 3, 27, []string{"", "  ╭─ The menu ─────────────╮", "  │   One      the first   │", "  │ ▸ Second               │", "  │   Three                │", "  ╰────────────────────────╯"}},
		{25, 8, 0, 25, []string{"", "   One      the first", " ▸ Second", "   Three", ""}}, // no room for the frame
		{40, 5, 0, 40, []string{"", "   One      the first", " ▸ Second", "   Three", ""}},
		{12, 3, 0, 12, []string{"", "   One", " ▸ Second"}},
	} {
		c := newCanvas(x.w, x.h)
		l := &list{sel: 1}
		drawMenu(&app{}, c, l, 0, x.h, "The menu", items)
		for i, want := range x.rows {
			got := rowText(c, i)
			if got != want && !(x.w == 12 && strings.HasPrefix(got, want)) {
				t.Errorf("%dx%d, row %d: %q, want %q", x.w, x.h, i, got, want)
			}
			if !strings.Contains(want, "▸") {
				continue
			}
			for col, cl := range c.lines[i] {
				in := col >= x.from && col < x.to
				if (cl.st == selected || cl.st == selectedNote) != in {
					t.Errorf("%dx%d, row %d, column %d: style %d", x.w, x.h, i, col, cl.st)
				}
			}
		}
	}
}

func TestMessage(t *testing.T) {
	a := &app{t: &terminal{w: 20, h: 5}}
	for _, x := range []struct {
		msg  string
		st   style
		want string
	}{{"", normal, " " + strings.Repeat("─", 18)}, {"Saved", success, " ✓ Saved"}, {"Bad", failure, " ✗ Bad"}, {"Sure?", question, " ● Sure?"}} {
		a.msg, a.msgStyle = x.msg, x.st
		c := newCanvas(20, 5)
		a.drawMessage(c)
		if got := rowText(c, 3); got != x.want {
			t.Errorf("%q: %q, want %q", x.msg, got, x.want)
		}
	}
}

func TestStyleOf(t *testing.T) {
	for _, x := range []struct {
		v      any
		isTime bool
		want   style
	}{{nil, false, faint}, {nil, true, faint}, {int64(1), false, number}, {int64(1), true, date}, {uint64(1), false, number},
		{1.5, false, number}, {true, false, boolean}, {[]byte{1}, false, rawBytes}, {"x", false, normal}} {
		if got := styleOf(x.v, x.isTime); got != x.want {
			t.Errorf("%v, %v: style %d, want %d", x.v, x.isTime, got, x.want)
		}
	}
}
