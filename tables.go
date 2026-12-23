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

// tableInfo is what is known about a table.
type tableInfo struct {
	name  string
	def   goisam.Def
	count int
	exact bool // count is all of them, and not only those counted in time
}

func (t tableInfo) records() string {
	if !t.exact {
		return fmt.Sprintf("> %d", t.count)
	}
	return fmt.Sprint(t.count)
}

// countTime is how long can be spent counting records.
const countTime = 200 * time.Millisecond

// tablesScreen is the list of tables of the file.
type tablesScreen struct {
	tables []tableInfo
	list   list
}

func (s *tablesScreen) title() string { return "" }

func (s *tablesScreen) hints() []hint {
	return []hint{
		{key: "enter", short: tr("records"), long: tr("show the records of the table")},
		{key: "s", short: tr("structure"), long: tr("show the fields and indexes, to change them")},
		{key: "a", short: tr("new table"), long: tr("make a new table"), writes: true},
		{key: "n", short: tr("rename"), long: tr("change the name of the table"), writes: true},
		{key: "x", short: tr("empty"), long: tr("delete all the records of the table"), writes: true},
		{key: "d", short: tr("delete"), long: tr("delete the table with all its records"), writes: true},
		{key: "m", short: tr("file"), long: tr("check, copy, compact, dump and load the file, or open another one")},
	}
}

func (s *tablesScreen) load(ctx context.Context, a *app) error {
	var tables []tableInfo
	deadline := time.Now().Add(countTime)
	err := a.db.ViewContext(ctx, func(tx *goisam.Tx) error {
		names, err := tx.Tables()
		if err != nil {
			return err
		}
		for _, name := range names {
			r, err := newReader(tx, view{table: name}, nil)
			if err != nil {
				return err
			}
			n, exact, err := r.count(deadline)
			if err != nil {
				return err
			}
			tables = append(tables, tableInfo{name, r.def, n, exact})
		}
		return nil
	})
	if err == nil {
		s.tables = tables
		s.list.clamp(len(tables))
	}
	return err
}

func (s *tablesScreen) draw(a *app, c *canvas, top, height int) {
	if len(s.tables) == 0 {
		c.put(top+1, 2, 0, tr("There are no tables."))
		return
	}
	var rows [][]string
	for _, t := range s.tables {
		var key []string
		for _, k := range t.def.Key {
			key = append(key, clean(k.Name))
		}
		rows = append(rows, []string{clean(t.name), t.records(), fmt.Sprint(len(t.def.Fields)), fmt.Sprint(len(t.def.Indexes)), strings.Join(key, ", ")})
	}
	drawTable(c, &s.list, top+1, height-1,
		[]column{{tr("Table"), false, strong}, {tr("Records"), true, number}, {tr("Fields"), true, number}, {tr("Indexes"), true, number}, {tr("Key"), false, link}}, rows)
}

func (s *tablesScreen) key(a *app, k string) error {
	if s.list.key(k, len(s.tables), a.bodyHeight()-2) {
		return nil
	}
	switch k {
	case "m":
		return a.push(fileMenu(a))
	case "a":
		return s.create(a)
	}
	if len(s.tables) == 0 {
		return nil
	}
	t := s.tables[s.list.sel]
	switch k {
	case "enter", "right":
		return a.push(newRecordsScreen(view{table: t.name, auto: true}))
	case "s":
		return a.push(&structureScreen{table: t.name})
	case "n":
		return s.rename(a, t.name)
	case "x":
		return s.empty(a, t)
	case "d", "del":
		return s.drop(a, t)
	}
	return nil
}

// changed loads the tables again, selects one, and says what was done.
func (s *tablesScreen) changed(a *app, name, format string, args ...any) error {
	if err := a.loadTop(); err != nil {
		return err
	}
	if i := slices.IndexFunc(s.tables, func(t tableInfo) bool { return t.name == name }); i >= 0 {
		s.list.sel = i
	}
	a.say(format, args...)
	return nil
}

// kinds are the types that a field can have, with those that a key can have
// first.
var kinds = []goisam.Kind{goisam.Int64, goisam.String, goisam.Uint64, goisam.Float64, goisam.Bool, goisam.Bytes}

const serialKind = "serial"

func kindOf(name string) goisam.Kind {
	for _, k := range kinds {
		if kindName(k) == name {
			return k
		}
	}
	return goisam.Int64
}

func (s *tablesScreen) create(a *app) error {
	title := tr("New table") + "\n" + tr("The other fields are added later, in the structure of the table.")
	var name string
	_, err := a.form(title, "", func(f *ginput.Form) {
		kind := ginput.NewSelect().WithPrompt(tr("Type of the key: ")).WithOption(serialKind, tr("int64, numbered by itself"))
		for _, k := range kinds[:3] {
			kind.WithOption(kindName(k), kindName(k))
		}
		f.Add("name", ginput.New(goisamNameLen).WithPrompt(tr("Name of the table: ")))
		f.Add("key", ginput.New(goisamNameLen).WithPrompt(tr("Field of the key: ")).WithDefault("id"))
		f.AddSelect("kind", kind)
		f.WithRules("name", ginput.Required()).WithRules("key", ginput.Required())
		f.OnSubmit(func(v map[string]string) error {
			name = v["name"]
			serial := v["kind"] == serialKind
			err := a.db.Update(func(tx *goisam.Tx) error {
				_, err := tx.CreateTable(goisam.Def{
					Name:   name,
					Fields: []goisam.Field{{Name: v["key"], Kind: kindOf(v["kind"]), Serial: serial}},
					Key:    []goisam.KeyField{{Name: v["key"]}},
				})
				return err
			})
			return keepOpen("name", err)
		})
	})
	if err != nil {
		return err
	}
	if err := s.changed(a, name, "Table made: %s", clean(name)); err != nil {
		return err
	}
	return a.push(&structureScreen{table: name})
}

// goisamNameLen is the maximum length of a name.
const goisamNameLen = 64

// keepOpen makes a form show an error without closing, so that what has been
// written is not lost. field is where the cursor goes.
func keepOpen(field string, err error) error {
	if err == nil {
		return nil
	}
	var v *ginput.ValidationError
	if errors.As(err, &v) {
		return err
	}
	return ginput.Invalid(field, explain(err))
}

func (s *tablesScreen) rename(a *app, old string) error {
	var name string
	err := a.askName(tr("Rename the table %s", clean(old)), old, func(v string) error {
		name = v
		return a.db.Update(func(tx *goisam.Tx) error { return tx.RenameTable(old, v) })
	})
	if err != nil {
		return err
	}
	a.times[name] = a.times[old]
	delete(a.times, old)
	return s.changed(a, name, "The table is now called %s", clean(name))
}

// askName asks for a new name for something, until do accepts it.
func (a *app) askName(title, old string, do func(name string) error) error {
	_, err := a.form(title, "", func(f *ginput.Form) {
		f.Add("name", ginput.New(goisamNameLen).WithPrompt(tr("New name: ")).WithDefault(clean(old)))
		f.WithRules("name", ginput.Required())
		f.OnSubmit(func(v map[string]string) error {
			if v["name"] == clean(old) {
				return nil
			}
			return keepOpen("name", do(v["name"]))
		})
	})
	return err
}

func (s *tablesScreen) empty(a *app, t tableInfo) error {
	title := tr("Delete the %s records of %s", t.records(), clean(t.name)) + "\n" + tr("This cannot be undone.")
	if err := a.confirmName(title, t.name); err != nil {
		return err
	}
	err := a.update(func(tx *goisam.Tx) error {
		table, err := tx.Table(t.name)
		if err != nil {
			return err
		}
		return table.Clear()
	})
	if err != nil {
		return err
	}
	return s.changed(a, t.name, "The table %s is empty", clean(t.name))
}

func (s *tablesScreen) drop(a *app, t tableInfo) error {
	title := tr("Delete the table %s, with %s records", clean(t.name), t.records()) + "\n" + tr("This cannot be undone.")
	if err := a.confirmName(title, t.name); err != nil {
		return err
	}
	if err := a.update(func(tx *goisam.Tx) error { return tx.DropTable(t.name) }); err != nil {
		return err
	}
	delete(a.times, t.name)
	return s.changed(a, "", "Table deleted: %s", clean(t.name))
}
