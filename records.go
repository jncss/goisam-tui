package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jncss/ginput"
	"github.com/jncss/goisam"
)

// maxColumn is the maximum width of a column.
const maxColumn = 40

// recordsScreen shows the records of a table in a grid. It only keeps in memory
// those on the screen, and each time reads the ones that are missing: no
// transaction stays open while the user thinks.
type recordsScreen struct {
	v     view
	def   goisam.Def
	times []bool
	index string // the one that is really used

	rows   []record
	sel    int
	col    int   // selected field
	left   int   // first field shown
	widths []int // they only grow, so that the columns do not dance

	count int
	exact bool
	find  []any // primary key to select in the next load
}

func newRecordsScreen(v view) *recordsScreen { return &recordsScreen{v: v} }

func (s *recordsScreen) title() string { return clean(s.v.table) }

func (s *recordsScreen) hints() []hint {
	return []hint{
		{key: "enter", short: tr("show"), long: tr("show the whole record")},
		{key: "a", short: tr("add"), long: tr("add a record"), writes: true},
		{key: "e", short: tr("edit"), long: tr("edit the record"), writes: true},
		{key: "c", long: tr("add a copy of the record, after editing it"), writes: true},
		{key: "d", short: tr("delete"), long: tr("delete the record"), writes: true},
		{key: "f", short: tr("filter"), long: tr("show only some records, by the selected field; it can be repeated")},
		{key: "F", long: tr("remove the filters")},
		{key: "o", short: tr("order"), long: tr("choose the order: the primary key or an index")},
		{key: "r", long: tr("reverse the order")},
		{key: "g", long: tr("show the records that refer to this one")},
		{key: "t", long: tr("show the field as a date, or as a number")},
		{key: "s", short: tr("structure"), long: tr("show the fields and indexes, to change them")},
		{key: "← →", long: tr("select another field")},
	}
}

// pageRows is how many records fit.
func (s *recordsScreen) pageRows(a *app) int { return max(1, a.bodyHeight()-2) }

// open runs f with a reader of the view.
func (s *recordsScreen) open(ctx context.Context, a *app, f func(r *reader) error) error {
	return a.db.ViewContext(ctx, func(tx *goisam.Tx) error {
		r, err := newReader(tx, s.v, s.times)
		if err != nil {
			return err
		}
		return f(r)
	})
}

func (s *recordsScreen) load(ctx context.Context, a *app) error {
	h := s.pageRows(a)
	return a.db.ViewContext(ctx, func(tx *goisam.Tx) error {
		t, err := tx.Table(s.v.table)
		if err != nil {
			return err
		}
		def, err := t.Def()
		if err != nil {
			return err
		}
		times := a.times[s.v.table]
		if len(times) != len(def.Fields) || s.def.Fields != nil && !sameFields(def, s.def) {
			if times, err = guessTimes(t, def); err != nil {
				return err
			}
			a.times[s.v.table] = times
		}
		// The definition can have changed meanwhile.
		v := s.v
		v.conds = slices.DeleteFunc(slices.Clone(v.conds), func(c cond) bool {
			i := fieldIndex(def, c.field)
			return i < 0 || c.op != opNull && c.op != opNotNull && c.val != nil && fmt.Sprintf("%T", zeroValue(def.Fields[i].Kind)) != fmt.Sprintf("%T", c.val)
		})
		if !slices.ContainsFunc(def.Indexes, func(ix goisam.Index) bool { return ix.Name == v.index }) {
			v.index = ""
		}
		r, err := newReader(tx, v, times)
		if err != nil {
			return err
		}
		var from []any
		var want []any
		if s.find != nil {
			row, err := t.Get(s.find...)
			if err == nil && r.matches(row) {
				from, want = r.position(row), s.find
			} else if err != nil && !errors.Is(err, goisam.ErrNotFound) {
				return err
			}
		}
		same := r.index == s.index && sameFields(def, s.def)
		if from == nil && same && len(s.rows) > 0 {
			from = s.rows[min(s.sel, len(s.rows)-1)].pos
			want = key(def, s.rows[min(s.sel, len(s.rows)-1)].row)
			// Leave the record in the same place of the screen.
			before, err := r.read(from, false, false, min(s.sel, h-1))
			if err != nil {
				return err
			}
			if len(before) > 0 {
				from = before[len(before)-1].pos
			}
		}
		rows, err := r.read(from, true, true, h)
		if err != nil {
			return err
		}
		if len(rows) < h && from != nil {
			before, err := r.read(from, false, false, h-len(rows))
			if err != nil {
				return err
			}
			slices.Reverse(before)
			rows = append(before, rows...)
		}
		n, exact := len(rows), len(rows) < h // then all of them are here
		if !exact {
			if n, exact, err = r.count(time.Now().Add(countTime)); err != nil {
				return err
			}
		}
		sel := min(s.sel, max(0, len(rows)-1))
		for i, rec := range rows {
			if want != nil && sameRow(key(def, rec.row), want) {
				sel = i
			}
		}
		if !same {
			s.widths = nil
		}
		s.v, s.def, s.times, s.index = v, def, times, r.index
		s.rows, s.sel, s.count, s.exact, s.find = rows, sel, n, exact, nil
		s.col = min(s.col, len(def.Fields)-1)
		s.measure()
		return nil
	})
}

// restart goes to the beginning after changing the order or the filters.
func (s *recordsScreen) restart(a *app, change func(v *view)) error {
	old := *s
	change(&s.v)
	s.rows, s.sel = nil, 0
	if err := a.loadTop(); err != nil {
		*s = old
		return err
	}
	return nil
}

func (s *recordsScreen) measure() {
	if len(s.widths) != len(s.def.Fields) {
		s.widths = make([]int, len(s.def.Fields))
		for i, f := range s.def.Fields {
			s.widths[i] = min(maxColumn, textWidth(clean(f.Name)))
		}
	}
	for _, rec := range s.rows {
		for i, v := range rec.row {
			s.widths[i] = max(s.widths[i], textWidth(s.cell(i, v)))
		}
	}
}

func (s *recordsScreen) cell(i int, v any) string {
	switch x := v.(type) { // do not convert megabytes to show a few characters
	case string:
		if len(x) > 1000 {
			v = strings.ToValidUTF8(x[:1000], "")
		}
	case []byte:
		if len(x) > 100 {
			v = x[:100]
		}
	}
	return shorten(format(v, s.times[i]), maxColumn)
}

// move moves the selection n records, reading those that are not on the screen.
func (s *recordsScreen) move(a *app, n int) error {
	h := s.pageRows(a)
	target := s.sel + n
	if len(s.rows) == 0 || target >= 0 && target < len(s.rows) {
		s.sel = max(0, min(target, len(s.rows)-1))
		return nil
	}
	var rows []record
	err := a.busy(tr("Searching…"), true, func(ctx context.Context) error {
		return s.open(ctx, a, func(r *reader) error {
			missing := max(target-len(s.rows)+1, -target)
			if n > 1 || n < -1 { // a whole page, so that the selection stays in its row
				missing = max(missing, h)
			}
			if n > 0 {
				more, err := r.read(s.rows[len(s.rows)-1].pos, true, false, missing)
				rows = append(slices.Clone(s.rows), more...)
				return err
			}
			more, err := r.read(s.rows[0].pos, false, false, missing)
			slices.Reverse(more)
			rows = append(more, s.rows...)
			target += len(more)
			return err
		})
	})
	if err != nil {
		return err
	}
	target = max(0, min(target, len(rows)-1))
	from := max(0, min(target-s.sel, len(rows)-h), target-h+1)
	s.rows, s.sel = rows[from:min(len(rows), from+h)], target-from
	s.measure()
	return nil
}

// goEnd goes to the first record, or to the last.
func (s *recordsScreen) goEnd(a *app, last bool) error {
	return a.busy(tr("Searching…"), true, func(ctx context.Context) error {
		return s.open(ctx, a, func(r *reader) error {
			rows, err := r.read(nil, !last, true, s.pageRows(a))
			if err != nil {
				return err
			}
			s.rows, s.sel = rows, 0
			if last {
				slices.Reverse(rows)
				s.sel = max(0, len(rows)-1)
			}
			s.measure()
			return nil
		})
	})
}

func (s *recordsScreen) draw(a *app, c *canvas, top, height int) {
	info := fmt.Sprint(s.count)
	if !s.exact {
		info = tr("more than %d", s.count)
	}
	info = tr("records: %s", info) + "  ·  " + tr("order: %s", s.orderName())
	col := c.put(top, 1, faint, info)
	for i, cd := range s.v.conds {
		sep := "  ·  "
		if i > 0 {
			sep = " " + tr("and") + " "
		}
		col = c.put(top, col, faint, sep)
		col = c.put(top, col, question, shorten(cd.String(), 50))
	}

	s.scrollColumns(c.w)
	h := height - 2
	if len(s.rows) == 0 {
		c.put(top+3, 2, 0, tr("There are no records."))
	}
	col = 1
	c.fill(top+1, header)
	for i := s.left; i < len(s.def.Fields) && col < c.w; i++ {
		f := s.def.Fields[i]
		right := isNumber(f.Kind) && !s.times[i]
		st := header
		if i == s.col {
			st = headerSel
		}
		c.put(top+1, col, st, pad(shorten(clean(f.Name), maxColumn), s.widths[i], right))
		for j := 0; j < min(h, len(s.rows)); j++ {
			v := s.rows[j].row[i]
			st := styleOf(v, s.times[i])
			if j == s.sel {
				if i == s.left {
					c.fill(top+2+j, selected)
				}
				st = selected
				if i == s.col {
					st = selectedCell
				} else if v == nil {
					st = selectedNote
				}
			}
			c.put(top+2+j, col, st, pad(s.cell(i, v), s.widths[i], right))
		}
		col += s.widths[i] + 2
	}
	if s.left > 0 {
		c.put(top+1, 0, keyCap, "‹")
	}
	if col-2 > c.w {
		c.put(top+1, c.w-1, keyCap, "›")
	}
}

// scrollColumns makes the selected field visible.
func (s *recordsScreen) scrollColumns(w int) {
	s.left = min(s.left, s.col)
	for s.left < s.col {
		width := 1
		for i := s.left; i <= s.col; i++ {
			width += s.widths[i] + 2
		}
		if width-2 <= w {
			break
		}
		s.left++
	}
}

func isNumber(k goisam.Kind) bool {
	return k == goisam.Int64 || k == goisam.Uint64 || k == goisam.Float64
}

func (s *recordsScreen) orderName() string {
	name := tr("primary key")
	if s.index != "" {
		name = clean(s.index)
	}
	if s.v.reverse {
		name += " " + tr("(reversed)")
	}
	return name
}

func (s *recordsScreen) key(a *app, k string) error {
	h := s.pageRows(a)
	switch k {
	case "up":
		return s.move(a, -1)
	case "down":
		return s.move(a, 1)
	case "pgup":
		return s.move(a, -h)
	case "pgdn":
		return s.move(a, h)
	case "home":
		return s.goEnd(a, false)
	case "end":
		return s.goEnd(a, true)
	case "left":
		s.col = max(0, s.col-1)
	case "right":
		s.col = min(len(s.def.Fields)-1, s.col+1)
	case "a", "ins":
		return s.edit(a, nil, nil)
	case "f", "/":
		return s.filter(a)
	case "F":
		return s.restart(a, func(v *view) { v.conds = nil })
	case "o":
		return a.push(s.orderMenu())
	case "r":
		return s.restart(a, func(v *view) { v.reverse = !v.reverse })
	case "t":
		return s.toggleTime(a)
	case "s":
		return a.push(&structureScreen{table: s.v.table})
	}
	if len(s.rows) == 0 {
		return nil
	}
	row := s.rows[s.sel].row
	switch k {
	case "enter":
		return a.push(&recordScreen{table: s.v.table, pk: key(s.def, row), from: s, field: s.col})
	case "e":
		return s.edit(a, row, nil)
	case "c":
		return s.edit(a, nil, row)
	case "d", "del":
		return s.delete(a, row)
	case "g":
		return showReferrers(a, s.def, row)
	}
	return nil
}

// edit edits a record, or adds one if old is nil, and selects it.
func (s *recordsScreen) edit(a *app, old, like []any) error {
	pk, err := editRecord(a, s.v.table, old, like)
	if err != nil {
		return err
	}
	s.find = pk
	if err := a.loadTop(); err != nil {
		return err
	}
	a.say("Record saved")
	if len(s.rows) == 0 || !sameRow(key(s.def, s.rows[s.sel].row), pk) {
		a.say("Record saved. The filters hide it")
	}
	return nil
}

func (s *recordsScreen) delete(a *app, row []any) error {
	if err := deleteRecord(a, s.def, row); err != nil {
		return err
	}
	if err := a.loadTop(); err != nil {
		return err
	}
	a.say("Record deleted")
	return nil
}

func (s *recordsScreen) toggleTime(a *app) error {
	if s.def.Fields[s.col].Kind != goisam.Int64 {
		return errors.New(tr("Only the int64 fields can be dates"))
	}
	s.times[s.col] = !s.times[s.col] // it is also the one in a.times
	s.widths = nil
	s.measure()
	return nil
}

func (s *recordsScreen) orderMenu() *menuScreen {
	m := &menuScreen{name: tr("Order")}
	add := func(index, label string, fields []goisam.KeyField) {
		if index == s.index {
			m.list.sel = len(m.items)
		}
		m.items = append(m.items, menuItem{label: label, detail: keyText(fields), do: func(a *app) error {
			return s.restart(a, func(v *view) { v.index, v.auto = index, false })
		}})
	}
	add("", tr("primary key"), s.def.Key)
	for _, ix := range s.def.Indexes {
		add(ix.Name, clean(ix.Name), ix.Fields)
	}
	return m
}

func sameFields(a, b goisam.Def) bool {
	return slices.EqualFunc(a.Fields, b.Fields, func(x, y goisam.Field) bool { return x.Name == y.Name && x.Kind == y.Kind })
}

// keyText describes the fields of a key, as they are written to make an index.
func keyText(fields []goisam.KeyField) string {
	var parts []string
	for _, k := range fields {
		p := clean(k.Name)
		if k.Text {
			p += " text"
		}
		if k.Desc {
			p += " desc"
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, ", ")
}

func (s *recordsScreen) filter(a *app) error {
	var c cond
	_, err := a.form(tr("Filter the records of %s", clean(s.v.table)), "", func(f *ginput.Form) {
		field := ginput.NewSelect().WithPrompt(tr("Field: ")).WithList(0)
		for _, fd := range s.def.Fields {
			field.WithOption(fd.Name, clean(fd.Name))
		}
		selected := s.def.Fields[s.col]
		op := ginput.NewSelect().WithPrompt(tr("Condition: "))
		for _, o := range operators {
			op.WithOption(o, translate(o))
		}
		if selected.Kind == goisam.String {
			op.WithDefault(opContains)
		}
		f.AddSelect("field", field.WithDefault(selected.Name))
		f.AddSelect("op", op)
		f.Add("value", ginput.New(1000).WithPrompt(tr("Value: ")))
		f.OnSubmit(func(v map[string]string) error {
			i := fieldIndex(s.def, v["field"])
			fd := s.def.Fields[i]
			c = cond{field: fd.Name, op: v["op"], shown: clean(v["value"])}
			switch c.op {
			case opNull, opNotNull:
			case opContains, opPrefix:
				if c.text = goisam.Fold(v["value"]); c.text == "" {
					return ginput.Invalid("value", tr("Write what to look for"))
				}
			default:
				val, err := parse(fd.Kind, s.times[i], v["value"])
				if err != nil {
					return ginput.Invalid("value", firstUpper(err.Error()))
				}
				c.val, c.shown = val, format(val, s.times[i])
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	return s.restart(a, func(v *view) { v.conds = append(slices.Clone(v.conds), c) })
}
