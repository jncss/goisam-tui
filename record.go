package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jncss/goisam"
)

// maxShown is how many bytes of a value are shown, at most.
const maxShown = 100_000

// recordScreen shows a whole record.
type recordScreen struct {
	table string
	pk    []any
	from  *recordsScreen // the list that it comes from, or nil
	field int            // selected

	def   goisam.Def
	row   []any
	times []bool
	top   int // first line shown
	lines int
}

func (s *recordScreen) title() string {
	var parts []string
	for _, v := range s.pk {
		parts = append(parts, shorten(format(v, false), 20))
	}
	name := strings.Join(parts, ", ")
	if s.from == nil {
		name = clean(s.table) + " " + name
	}
	return name
}

func (s *recordScreen) hints() []hint {
	var hs []hint
	if slices.ContainsFunc(s.def.Fields, func(f goisam.Field) bool { return f.Ref != "" }) {
		hs = append(hs, hint{key: "enter", short: tr("follow"), long: tr("show the record that the field refers to")})
	}
	hs = append(hs, []hint{
		{key: "e", short: tr("edit"), long: tr("edit the record"), writes: true},
		{key: "d", short: tr("delete"), long: tr("delete the record"), writes: true},
		{key: "g", short: tr("referring"), long: tr("show the records that refer to this one")},
		{key: "t", long: tr("show the field as a date, or as a number")},
	}...)
	if s.from != nil {
		hs = append(hs, hint{key: "← →", short: tr("others"), long: tr("previous and next record")})
	}
	return hs
}

func (s *recordScreen) load(ctx context.Context, a *app) error {
	return a.db.ViewContext(ctx, func(tx *goisam.Tx) error {
		t, err := tx.Table(s.table)
		if err != nil {
			return err
		}
		def, err := t.Def()
		if err != nil {
			return err
		}
		row, err := t.Get(s.pk...)
		if err != nil {
			return err
		}
		times := a.times[s.table]
		if len(times) != len(def.Fields) {
			if times, err = timeFields(t, def); err != nil {
				return err
			}
			a.times[s.table] = times
		}
		s.def, s.row, s.times = def, row, times
		s.field = min(s.field, len(def.Fields)-1)
		return nil
	})
}

// text returns the lines of a value.
func (s *recordScreen) text(i, width int) []string {
	v, note := s.row[i], ""
	switch x := v.(type) {
	case string:
		if len(x) > maxShown {
			note, v = tr("… (%d bytes)", len(x)), strings.ToValidUTF8(x[:maxShown], "")
		}
	case []byte:
		if len(x) > maxShown/2 {
			note, v = tr("… (%d bytes)", len(x)), x[:maxShown/2]
		}
	}
	var lines []string
	if x, ok := v.(string); ok && strings.Contains(x, "\n") {
		for _, l := range strings.Split(x, "\n") {
			lines = append(lines, wrap(clean(strings.ReplaceAll(l, "\t", "    ")), width)...)
		}
	} else if b, ok := v.([]byte); ok {
		lines = wrap("0x"+hex.EncodeToString(b), width)
	} else {
		lines = wrap(format(v, s.times[i]), width)
	}
	if note != "" {
		lines = append(lines, note)
	}
	return lines
}

func (s *recordScreen) draw(a *app, c *canvas, top, height int) {
	name := 0
	for _, f := range s.def.Fields {
		name = max(name, textWidth(clean(f.Name)))
	}
	name = min(name, c.w/3)
	type line struct {
		field int
		text  string
		first bool
	}
	var lines []line
	first, last := 0, 0 // of the selected field
	for i := range s.def.Fields {
		if i == s.field {
			first = len(lines)
		}
		for j, l := range s.text(i, max(1, c.w-name-6)) {
			lines = append(lines, line{i, l, j == 0})
		}
		if i == s.field {
			last = len(lines) - 1
		}
	}
	h := max(1, height-1)
	s.lines = len(lines)
	// Within a field that does not fit, the arrows move the text: see key.
	if last-first+1 <= h {
		s.top = max(min(s.top, first), last-h+1)
	} else {
		s.top = max(min(s.top, last-h+1), first)
	}
	s.top = max(0, min(s.top, len(lines)-h))
	for i, l := range lines[s.top:min(len(lines), s.top+h)] {
		row := top + 1 + i
		st := label
		if l.field == s.field {
			st = selected
		}
		if l.first {
			c.put(row, 2, st, pad(shorten(clean(s.def.Fields[l.field].Name), name), name, false))
		}
		col := c.put(row, name+4, styleOf(s.row[l.field], s.times[l.field]), l.text)
		if ref := s.def.Fields[l.field].Ref; l.first && ref != "" && s.row[l.field] != nil {
			c.put(row, col, link, "  → "+clean(ref))
		}
	}
}

func (s *recordScreen) key(a *app, k string) error {
	h := max(1, a.bodyHeight()-1)
	// scroll moves the text if the selected field has more of it hidden.
	scroll := func(n int) bool {
		old := s.top
		c := newCanvas(a.t.w, a.t.h)
		s.top += n
		s.draw(a, c, 1, a.bodyHeight())
		return s.top != old && n*(s.top-old) > 0
	}
	switch k {
	case "up", "down":
		n := map[string]int{"up": -1, "down": 1}[k]
		if len(s.text(s.field, max(1, a.t.w-a.t.w/3-6))) >= h && scroll(n) {
			return nil
		}
		s.field = max(0, min(s.field+n, len(s.def.Fields)-1))
	case "pgup":
		if !scroll(-h) {
			s.field = 0
		}
	case "pgdn":
		if !scroll(h) {
			s.field = len(s.def.Fields) - 1
		}
	case "home":
		s.field, s.top = 0, 0
	case "end":
		s.field, s.top = len(s.def.Fields)-1, s.lines
	case "left", "right":
		if s.from == nil {
			return nil
		}
		n := map[string]int{"left": -1, "right": 1}[k]
		if err := s.from.move(a, n); err != nil {
			return err
		}
		s.pk, s.top = key(s.from.def, s.from.rows[s.from.sel].row), 0
		return a.loadTop()
	case "t":
		if s.def.Fields[s.field].Kind != goisam.Int64 {
			return errors.New(tr("Only the int64 fields can be dates"))
		}
		s.times[s.field] = !s.times[s.field]
	case "enter":
		f, v := s.def.Fields[s.field], s.row[s.field]
		if f.Ref == "" || v == nil {
			return nil
		}
		return a.push(&recordScreen{table: f.Ref, pk: []any{v}})
	case "e":
		if _, err := editRecord(a, s.table, s.row, nil); err != nil {
			return err
		}
		if err := a.loadTop(); err != nil {
			return err
		}
		a.say("Record saved")
	case "d", "del":
		if err := deleteRecord(a, s.def, s.row); err != nil {
			return err
		}
		if err := a.pop(); err != nil {
			return err
		}
		a.say("Record deleted")
	case "g":
		return showReferrers(a, s.def, s.row)
	}
	return nil
}

// deleteRecord deletes a record after asking. It tells how many others go with
// it.
func deleteRecord(a *app, def goisam.Def, row []any) error {
	pk := key(def, row)
	var name []string
	for _, v := range pk {
		name = append(name, shorten(format(v, false), 30))
	}
	refs, err := referrers(a, def.Name)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(refs, func(r referrer) bool { return r.cascade }) {
		err = a.ask("Delete the record %s, and those of other tables that belong to it?", strings.Join(name, ", "))
	} else {
		err = a.ask("Delete the record %s?", strings.Join(name, ", "))
	}
	if err != nil {
		return err
	}
	return a.update(func(tx *goisam.Tx) error {
		t, err := tx.Table(def.Name)
		if err != nil {
			return err
		}
		if err := unchanged(t, def, row); err != nil {
			return err
		}
		return t.Delete(pk...)
	})
}

// unchanged checks that a record is still as the user has seen it.
func unchanged(t *goisam.Table, def goisam.Def, row []any) error {
	now, err := t.Get(key(def, row)...)
	if err != nil {
		return err
	}
	if !sameRow(now, row) {
		return errors.New(tr("Another program has changed this record: read it again with F5"))
	}
	return nil
}

// referrer is a field that refers to a table.
type referrer struct {
	table, field string
	cascade      bool
}

func referrers(a *app, table string) (refs []referrer, err error) {
	err = a.view(func(tx *goisam.Tx) error {
		names, err := tx.Tables()
		if err != nil {
			return err
		}
		for _, name := range names {
			t, err := tx.Table(name)
			if err != nil {
				return err
			}
			def, err := t.Def()
			if err != nil {
				return err
			}
			for _, f := range def.Fields {
				if f.Ref == table {
					refs = append(refs, referrer{name, f.Name, f.Cascade})
				}
			}
		}
		return nil
	})
	return refs, err
}

// showReferrers shows the records that refer to one. If more than one field can,
// it asks which.
func showReferrers(a *app, def goisam.Def, row []any) error {
	refs, err := referrers(a, def.Name)
	if err != nil {
		return err
	}
	if len(refs) == 0 {
		return errors.New(tr("No table refers to this one"))
	}
	pk := key(def, row)[0] // a table that others refer to has a single field in the key
	m := &menuScreen{name: tr("Records that refer to %s", shorten(format(pk, false), 30))}
	for _, r := range refs {
		c := cond{field: r.field, op: opEqual, val: pk, shown: format(pk, false)}
		v := view{table: r.table, auto: true, conds: []cond{c}}
		detail := ""
		err := a.view(func(tx *goisam.Tx) error {
			rd, err := newReader(tx, v, nil)
			if err != nil {
				return err
			}
			n, _, err := rd.count(noDeadline)
			detail = fmt.Sprint(n)
			return err
		})
		if err != nil {
			return err
		}
		m.items = append(m.items, menuItem{label: clean(r.table) + "." + clean(r.field), detail: detail,
			do: func(a *app) error { return a.push(newRecordsScreen(v)) }})
	}
	if len(refs) == 1 {
		return m.items[0].do(a)
	}
	return a.push(m)
}
