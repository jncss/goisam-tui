package main

import (
	"cmp"
	"context"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jncss/goisam"
)

// memoryApp returns an application on a database in memory, without a terminal.
func memoryApp(t *testing.T, height int, def goisam.Def, rows ...[]any) *app {
	t.Helper()
	db, err := goisam.OpenMemory(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	err = db.Update(func(tx *goisam.Tx) error {
		table, err := tx.CreateTable(def)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := table.Insert(r...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// It has no terminal to tell that it is busy.
	return &app{t: &terminal{w: 80, h: height}, db: db, times: map[string][]bool{}, screens: []screen{&welcomeScreen{}}, busyDelay: time.Hour}
}

var itemsDef = goisam.Def{
	Name: "items",
	Fields: []goisam.Field{
		{Name: "id", Kind: goisam.Int64, Serial: true},
		{Name: "n", Kind: goisam.Int64, Nullable: true},
		{Name: "s", Kind: goisam.String},
	},
	Key: []goisam.KeyField{{Name: "id"}},
	Indexes: []goisam.Index{
		{Name: "n", Fields: []goisam.KeyField{{Name: "n"}}},
		{Name: "sn", Fields: []goisam.KeyField{{Name: "s", Text: true}, {Name: "n", Desc: true}}},
	},
}

// compareItems is the order of an index of itemsDef, written independently.
func compareItems(index string, a, b []any) int {
	n := func(a, b any) int {
		switch {
		case a == nil && b == nil:
			return 0
		case a == nil:
			return -1
		case b == nil:
			return 1
		}
		return cmp.Compare(a.(int64), b.(int64))
	}
	c := 0
	switch index {
	case "n":
		c = n(a[1], b[1])
	case "sn":
		c = cmp.Or(strings.Compare(goisam.Fold(a[2].(string)), goisam.Fold(b[2].(string))), -n(a[1], b[1]))
	}
	return cmp.Or(c, cmp.Compare(a[0].(int64), b[0].(int64)))
}

// TestRecordsRandom moves at random around a table, in any order and with any
// filter, and compares each screen with all the records sorted in memory.
func TestRecordsRandom(t *testing.T) {
	for seed := range int64(150) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			testRecordsRandom(t, rand.New(rand.NewSource(seed)))
		})
	}
}

func testRecordsRandom(t *testing.T, rnd *rand.Rand) {
	words := []string{"Anna", "ANNA", "Ànna", "Bernat", "", "zoe"}
	newRow := func() []any {
		var n any
		if rnd.Intn(4) > 0 {
			n = int64(rnd.Intn(4))
		}
		return []any{nil, n, words[rnd.Intn(len(words))]}
	}
	all := make([][]any, rnd.Intn(40))
	for i := range all {
		all[i] = newRow()
	}
	a := memoryApp(t, 6+rnd.Intn(12), itemsDef, all...)
	for i := range all {
		all[i][0] = int64(i + 1)
	}
	next := int64(len(all) + 1)
	s := newRecordsScreen(view{table: "items", auto: rnd.Intn(2) == 0})
	if err := a.push(s); err != nil {
		t.Fatal(err)
	}

	filters := []struct {
		c  cond
		ok func(r []any) bool
	}{
		{cond{field: "n", op: opEqual, val: int64(2)}, func(r []any) bool { return r[1] == int64(2) }},
		{cond{field: "n", op: opNot, val: int64(2)}, func(r []any) bool { return r[1] != int64(2) }},
		{cond{field: "n", op: opNull}, func(r []any) bool { return r[1] == nil }},
		{cond{field: "n", op: opNotNull}, func(r []any) bool { return r[1] != nil }},
		{cond{field: "n", op: opLessEq, val: int64(1)}, func(r []any) bool { return r[1] != nil && r[1].(int64) <= 1 }},
		{cond{field: "n", op: opMore, val: int64(1)}, func(r []any) bool { return r[1] != nil && r[1].(int64) > 1 }},
		{cond{field: "s", op: opEqual, val: "Anna"}, func(r []any) bool { return r[2] == "Anna" }},
		{cond{field: "s", op: opPrefix, text: "an"}, func(r []any) bool { return strings.HasSuffix(strings.ToLower(r[2].(string)), "nna") }},
		{cond{field: "s", op: opContains, text: "o"}, func(r []any) bool { return r[2] == "zoe" }},
	}
	var active []func(r []any) bool

	expected := func() [][]any {
		var rows [][]any
		for _, r := range all {
			if !slices.ContainsFunc(active, func(ok func([]any) bool) bool { return !ok(r) }) {
				rows = append(rows, r)
			}
		}
		slices.SortFunc(rows, func(x, y []any) int {
			c := compareItems(s.index, x, y)
			if s.v.reverse {
				return -c
			}
			return c
		})
		return rows
	}
	selected := func(rows [][]any) int {
		if len(s.rows) == 0 {
			return 0
		}
		return slices.IndexFunc(rows, func(r []any) bool { return sameRow(r, s.rows[s.sel].row) })
	}

	for step := range 60 {
		h := s.pageRows(a)
		rows := expected()
		was := selected(rows)
		want := -1 // the record that has to be selected
		top := -1  // the first one that has to be on the screen
		first := was - s.sel
		var err error
		action := ""
		press := func(k string, to int) {
			action = k
			want = max(0, min(to, len(rows)-1))
			err = a.handle(k)
		}
		switch rnd.Intn(16) {
		case 0, 1:
			press("up", was-1)
		case 2, 3, 4:
			press("down", was+1)
		case 5:
			press("pgup", was-h)
			if was >= h {
				top = max(0, first-h)
			}
		case 6, 7:
			press("pgdn", was+h)
			if was+h < len(rows) {
				top = min(first+h, len(rows)-h)
			}
		case 8:
			press("home", 0)
		case 9:
			press("end", len(rows)-1)
		case 10:
			action = "r"
			err = a.handle("r")
			want = 0
		case 11:
			action = "order"
			ix := []string{"", "n", "sn"}[rnd.Intn(3)]
			err = s.restart(a, func(v *view) { v.index, v.auto = ix, false })
			want = 0
		case 12:
			if len(active) > 1 {
				action, active = "F", nil
				err = a.handle("F")
			} else {
				f := filters[rnd.Intn(len(filters))]
				action, active = "filter "+f.c.String(), append(active, f.ok)
				err = s.restart(a, func(v *view) { v.conds = append(slices.Clone(v.conds), f.c) })
			}
			want = 0
		case 13:
			action = "resize"
			a.t.h = 4 + rnd.Intn(14)
			err = a.loadTop()
			want = was
		case 14:
			if len(rows) == 0 {
				continue
			}
			action = "delete"
			pk := rows[was][0]
			err = a.db.Update(func(tx *goisam.Tx) error {
				table, err := tx.Table("items")
				if err != nil {
					return err
				}
				return table.Delete(pk)
			})
			all = slices.DeleteFunc(all, func(r []any) bool { return r[0] == pk })
			if err == nil {
				err = a.loadTop()
			}
		case 15:
			action = "insert"
			r := newRow()
			err = a.db.Update(func(tx *goisam.Tx) error {
				table, err := tx.Table("items")
				if err != nil {
					return err
				}
				return table.Insert(r...)
			})
			r[0] = next
			next++
			all = append(all, r)
			s.find = []any{r[0]}
			if err == nil {
				err = a.loadTop()
			}
			want = slices.IndexFunc(expected(), func(x []any) bool { return x[0] == r[0] })
		}
		if err != nil {
			t.Fatalf("step %d, %s: %v", step, action, err)
		}

		rows, h = expected(), s.pageRows(a)
		var got [][]any
		for _, r := range s.rows {
			got = append(got, r.row)
		}
		sel := selected(rows)
		from := sel - s.sel
		if len(got) != min(h, len(rows)) || from < 0 || from+len(got) > len(rows) || !slices.EqualFunc(got, rows[from:from+len(got)], sameRow) {
			t.Fatalf("step %d, %s: on the screen (%d rows, %d selected)\n%v\nof\n%v", step, action, h, s.sel, got, rows)
		}
		if want >= 0 && len(rows) > 0 && sel != want {
			t.Fatalf("step %d, %s: selected %d, want %d of\n%v", step, action, sel, want, rows)
		}
		if top >= 0 && from != top {
			t.Fatalf("step %d, %s: the screen begins at %d, want %d (%d rows)", step, action, from, top, h)
		}
		if s.count != len(rows) || !s.exact {
			t.Fatalf("step %d, %s: count %d (exact %v), want %d", step, action, s.count, s.exact, len(rows))
		}
	}
}

// An equality on the fields of an index reads only those records.
func TestReaderUsesIndex(t *testing.T) {
	a := memoryApp(t, 20, itemsDef, []any{nil, 1, "a"}, []any{nil, 2, "b"})
	for _, c := range []struct {
		v      view
		index  string
		prefix int
	}{
		{view{auto: true}, "", 0},
		{view{auto: true, conds: []cond{{field: "n", op: opEqual, val: int64(1)}}}, "n", 1},
		{view{auto: true, conds: []cond{{field: "n", op: opEqual, val: int64(1)}, {field: "s", op: opEqual, val: "a"}}}, "sn", 2},
		{view{auto: true, conds: []cond{{field: "n", op: opMore, val: int64(1)}}}, "", 0},
		{view{conds: []cond{{field: "n", op: opEqual, val: int64(1)}}}, "", 0}, // the order was chosen
		{view{index: "sn", conds: []cond{{field: "s", op: opEqual, val: "a"}}}, "sn", 1},
		{view{index: "sn", conds: []cond{{field: "id", op: opEqual, val: int64(1)}}}, "sn", 0},
	} {
		c.v.table = "items"
		err := a.db.View(func(tx *goisam.Tx) error {
			r, err := newReader(tx, c.v, nil)
			if err == nil && (r.index != c.index || len(r.prefix) != c.prefix) {
				t.Errorf("%v: index %q with %v, want %q with %d values", c.v, r.index, r.prefix, c.index, c.prefix)
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
}

// A search that finds nothing can be stopped.
func TestReadCancelled(t *testing.T) {
	a := memoryApp(t, 20, itemsDef, []any{nil, 1, "a"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := newRecordsScreen(view{table: "items"}).load(ctx, a); err == nil {
		t.Error("the load went on after cancelling it")
	}
}

func TestListVisible(t *testing.T) {
	l := &list{}
	for _, c := range []struct {
		k        string
		sel, top int
	}{
		{"down", 1, 0}, {"down", 2, 0}, {"down", 3, 1}, {"up", 2, 1}, {"up", 1, 1}, {"up", 0, 0}, {"up", 0, 0},
		{"pgdn", 3, 1}, {"end", 6, 4}, {"down", 6, 4}, {"pgup", 3, 3}, {"home", 0, 0},
	} {
		l.key(c.k, 7, 3)
		if from, to := l.visible(7, 3); l.sel != c.sel || from != c.top || to != c.top+3 {
			t.Errorf("%s: selected %d, shown %d to %d; want %d, from %d", c.k, l.sel, from, to, c.sel, c.top)
		}
	}
	if from, to := l.visible(0, 3); from != 0 || to != 0 {
		t.Errorf("empty: %d to %d", from, to)
	}
}
