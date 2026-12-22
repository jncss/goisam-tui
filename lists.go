package main

import (
	"context"
	"strings"
)

// list is a column of rows with one selected, which scrolls as needed.
type list struct {
	sel, top int
}

// key moves the selection, and reports whether k is one of its keys.
func (l *list) key(k string, n, height int) bool {
	switch k {
	case "up":
		l.sel--
	case "down":
		l.sel++
	case "pgup":
		l.sel -= height
	case "pgdn":
		l.sel += height
	case "home":
		l.sel = 0
	case "end":
		l.sel = n - 1
	default:
		return false
	}
	l.clamp(n)
	return true
}

func (l *list) clamp(n int) { l.sel = max(0, min(l.sel, n-1)) }

// visible returns the rows to show, which include the selected one.
func (l *list) visible(n, height int) (from, to int) {
	l.clamp(n)
	l.top = max(0, min(l.top, n-height, l.sel), l.sel-height+1)
	return l.top, min(n, l.top+height)
}

// drawTable draws rows in columns below a header, with one selected. The columns
// of right are aligned to that side.
func drawTable(c *canvas, l *list, top, height int, header []string, right []bool, rows [][]string) {
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = textWidth(h)
		for _, r := range rows {
			widths[i] = max(widths[i], textWidth(r[i]))
		}
	}
	draw := func(row int, st style, cells []string) {
		col := 1
		for i, s := range cells {
			col = c.put(row, col, st, pad(s, widths[i], right != nil && right[i])) + 2
		}
	}
	draw(top, bold|underline, header)
	from, to := l.visible(len(rows), height-1)
	for i := from; i < to; i++ {
		st := style(0)
		if i == l.sel {
			st = reverse
			c.fill(top+1+i-from, st)
		}
		draw(top+1+i-from, st, rows[i])
	}
}

// menuItem is something to choose in a menuScreen.
type menuItem struct {
	label, detail string
	writes        bool
	do            func(a *app) error
}

// menuScreen lets the user choose one of several items.
type menuScreen struct {
	name  string
	items []menuItem
	stay  bool // it stays open after doing something
	list  list
}

func (s *menuScreen) title() string { return s.name }

func (s *menuScreen) hints() []hint {
	return []hint{{key: "enter", short: tr("choose"), long: tr("choose the selected line")}}
}

func (s *menuScreen) load(context.Context, *app) error { return nil }

func (s *menuScreen) draw(a *app, c *canvas, top, height int) {
	drawMenu(a, c, &s.list, top, height, s.items)
}

func drawMenu(a *app, c *canvas, l *list, top, height int, items []menuItem) {
	w := 0
	for _, it := range items {
		w = max(w, textWidth(it.label))
	}
	from, to := l.visible(len(items), height-1)
	for i := from; i < to; i++ {
		it, row, st := items[i], top+1+i-from, style(0)
		if it.writes && !a.canWrite() {
			st = dim
		}
		if i == l.sel {
			st |= reverse
			c.fill(row, reverse)
		}
		col := c.put(row, 2, st, pad(it.label, w, false))
		c.put(row, col+3, st|dim, it.detail)
	}
}

func (s *menuScreen) key(a *app, k string) error {
	if s.list.key(k, len(s.items), a.bodyHeight()-1) || k != "enter" || len(s.items) == 0 {
		return nil
	}
	return chooseItem(a, s.items[s.list.sel], s.stay)
}

func chooseItem(a *app, it menuItem, stay bool) error {
	if it.writes && !a.canWrite() {
		return errReadOnly()
	}
	if !stay {
		a.screens = a.screens[:len(a.screens)-1]
	}
	return it.do(a)
}

// textScreen shows some lines of text.
type textScreen struct {
	name  string
	lines []string
	top   int
	max   int
}

func (s *textScreen) title() string { return s.name }

func (s *textScreen) hints() []hint { return nil }

func (s *textScreen) load(context.Context, *app) error { return nil }

func (s *textScreen) draw(a *app, c *canvas, top, height int) {
	var lines []string
	for _, l := range s.lines {
		lines = append(lines, wrapWords(l, max(1, c.w-3))...)
	}
	s.max = max(0, len(lines)-height+1)
	s.top = max(0, min(s.top, s.max))
	for i, l := range lines[s.top:] {
		if i+1 >= height {
			break
		}
		c.put(top+1+i, 2, 0, l)
	}
}

func (s *textScreen) key(a *app, k string) error {
	switch h := a.bodyHeight() - 1; k {
	case "up":
		s.top--
	case "down":
		s.top++
	case "pgup":
		s.top -= h
	case "pgdn", " ":
		s.top += h
	case "home":
		s.top = 0
	case "end":
		s.top = s.max
	case "enter":
		return a.pop()
	}
	return nil
}

func helpScreen(s screen) *textScreen {
	t := &textScreen{name: tr("Help")}
	hs := append(s.hints(),
		hint{key: "↑ ↓ " + tr("PgUp PgDn Home End"), long: tr("move")},
		hint{key: "f5", long: tr("read the data again")},
		hint{key: "esc", long: tr("go back; the same as Ctrl-C")},
		hint{key: "q", long: tr("quit")})
	w := 0
	for _, h := range hs {
		w = max(w, textWidth(keyName(h.key)))
	}
	for _, h := range hs {
		t.lines = append(t.lines, pad(keyName(h.key), w, false)+"   "+h.long)
	}
	if _, ok := s.(*recordsScreen); ok {
		t.lines = append(t.lines, "", tr("Dates are in UTC. goisam stores them as int64: the fields whose values all look like dates are shown so, and t changes it."))
	}
	return t
}

// firstUpper writes the beginning of a sentence.
func firstUpper(s string) string {
	for i, r := range s {
		if i == 0 {
			return strings.ToUpper(string(r)) + s[len(string(r)):]
		}
	}
	return s
}
