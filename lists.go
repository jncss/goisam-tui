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

// column is one of drawTable.
type column struct {
	name  string
	right bool // aligned to that side
	st    style
}

// drawTable draws rows in columns below a header, with one selected.
func drawTable(c *canvas, l *list, top, height int, columns []column, rows [][]string) {
	widths := make([]int, len(columns))
	c.fill(top, header)
	col := 1
	for i, cl := range columns {
		widths[i] = textWidth(cl.name)
		for _, r := range rows {
			widths[i] = max(widths[i], textWidth(r[i]))
		}
		col = c.put(top, col, header, pad(cl.name, widths[i], cl.right)) + 2
	}
	from, to := l.visible(len(rows), height-1)
	for i := from; i < to; i++ {
		row := top + 1 + i - from
		if i == l.sel {
			c.fill(row, selected)
		}
		col := 1
		for j, cl := range columns {
			st := cl.st
			if i == l.sel {
				st = selected
			}
			col = c.put(row, col, st, pad(rows[i][j], widths[j], cl.right)) + 2
		}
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
	drawMenu(a, c, &s.list, top, height, s.name, s.items)
}

// drawMenu draws the items in a frame, if there is room for it.
func drawMenu(a *app, c *canvas, l *list, top, height int, title string, items []menuItem) {
	w, details := 0, 0
	for _, it := range items {
		w = max(w, textWidth(it.label))
		details = max(details, textWidth(it.detail))
	}
	left, right := 0, c.w // of the selected row
	if width := w + details + 11; width+4 <= c.w && len(items)+3 <= height {
		c.box(top+1, 2, len(items)+2, width, title)
		left, right = 3, width+1
		top++
	}
	from, to := l.visible(len(items), height-1)
	for i := from; i < to; i++ {
		it, row, st, note := items[i], top+1+i-from, normal, faint
		if it.writes && !a.canWrite() {
			st = faint
		}
		mark := "  "
		if i == l.sel {
			st, note, mark = selected, selectedNote, "▸ "
			c.restyle(row, left, right, st)
		}
		col := c.put(row, left+1, st, mark+pad(it.label, w, false))
		c.put(row, col+3, note, it.detail)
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
	name   string
	lines  []string
	heads  int // the first columns of each line are the name of the rest
	headSt style
	notes  int // but not in so many of the last lines
	top    int
	max    int
}

func (s *textScreen) title() string { return s.name }

func (s *textScreen) hints() []hint { return nil }

func (s *textScreen) load(context.Context, *app) error { return nil }

func (s *textScreen) draw(a *app, c *canvas, top, height int) {
	var lines []string
	first := map[int]bool{} // those that begin a line, and not go on with it
	for i, l := range s.lines {
		first[len(lines)] = i < len(s.lines)-s.notes
		lines = append(lines, wrapWords(l, max(1, c.w-3))...)
	}
	s.max = max(0, len(lines)-height+1)
	s.top = max(0, min(s.top, s.max))
	for i, l := range lines[s.top:] {
		if i+1 >= height {
			break
		}
		c.put(top+1+i, 2, normal, l)
		if first[s.top+i] {
			c.restyle(top+1+i, 2, 2+s.heads, s.headSt)
		}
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
	t.heads, t.headSt = w, keyCap
	for _, h := range hs {
		t.lines = append(t.lines, pad(keyName(h.key), w, false)+"   "+h.long)
	}
	if _, ok := s.(*recordsScreen); ok {
		t.lines, t.notes = append(t.lines, "", tr("Dates are in UTC. The fields that the file marks as dates, or whose values all look like dates, are shown so, and t changes it.")), 1
	}
	t.lines, t.notes = append(t.lines, "", versionLine()), t.notes+2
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
