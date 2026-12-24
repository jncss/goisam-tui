package main

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jncss/ginput"
	"github.com/jncss/goisam"
)

// structureScreen shows the fields of a table, and then its indexes.
type structureScreen struct {
	table  string
	def    goisam.Def
	serial int64
	list   list
}

func (s *structureScreen) title() string { return clean(s.table) + ": " + tr("structure") }

func (s *structureScreen) hints() []hint {
	return []hint{
		{key: "a", short: tr("add field"), long: tr("add a field"), writes: true},
		{key: "i", short: tr("add index"), long: tr("add an index"), writes: true},
		{key: "n", short: tr("rename"), long: tr("change the name of the field or index"), writes: true},
		{key: "d", short: tr("delete"), long: tr("delete the field or index"), writes: true},
		{key: "l", short: tr("reference"), long: tr("make the field refer to another table, or stop it"), writes: true},
		{key: "t", short: tr("date"), long: tr("mark the int64 field as a date, or stop it"), writes: true},
	}
}

func (s *structureScreen) load(ctx context.Context, a *app) error {
	return a.db.ViewContext(ctx, func(tx *goisam.Tx) error {
		t, err := tx.Table(s.table)
		if err != nil {
			return err
		}
		def, err := t.Def()
		if err != nil {
			return err
		}
		s.def, s.serial = def, t.LastSerial()
		return nil
	})
}

func (s *structureScreen) len() int { return len(s.def.Fields) + len(s.def.Indexes) }

func (s *structureScreen) draw(a *app, c *canvas, top, height int) {
	var rows [][]string
	for _, f := range s.def.Fields {
		rows = append(rows, []string{clean(f.Name), kindName(f.Kind), strings.Join(s.notes(f), "  ·  ")})
	}
	for _, ix := range s.def.Indexes {
		kind := tr("index")
		if ix.Unique {
			kind = tr("unique index")
		}
		rows = append(rows, []string{clean(ix.Name), kind, keyText(ix.Fields)})
	}
	drawTable(c, &s.list, top+1, height-1, []column{{tr("Name"), false, strong}, {tr("Type"), false, number}, {tr("Details"), false, faint}}, rows)
}

func (s *structureScreen) notes(f goisam.Field) (notes []string) {
	if i := slices.IndexFunc(s.def.Key, func(k goisam.KeyField) bool { return k.Name == f.Name }); i >= 0 {
		note := tr("key")
		if len(s.def.Key) > 1 {
			note += " " + strconv.Itoa(i+1)
		}
		if s.def.Key[i].Desc {
			note += " desc"
		}
		notes = append(notes, note)
	}
	if f.Time {
		notes = append(notes, tr("date"))
	}
	if f.Serial {
		notes = append(notes, tr("numbered by itself (last: %d)", s.serial))
	}
	if f.Nullable {
		notes = append(notes, tr("can be NULL"))
	}
	if f.Ref != "" {
		note := tr("refers to %s", clean(f.Ref))
		if f.Cascade {
			note += " (" + tr("deleted with it") + ")"
		}
		notes = append(notes, note)
	}
	return notes
}

func (s *structureScreen) key(a *app, k string) error {
	if s.list.key(k, s.len(), a.bodyHeight()-2) {
		return nil
	}
	var field *goisam.Field
	var index *goisam.Index
	if i := s.list.sel; i < len(s.def.Fields) {
		field = &s.def.Fields[i]
	} else {
		index = &s.def.Indexes[i-len(s.def.Fields)]
	}
	switch k {
	case "a":
		return s.addField(a)
	case "i":
		return s.addIndex(a, field)
	case "n":
		if index != nil {
			return s.rename(a, index.Name, (*goisam.Table).RenameIndex, s.changedIndex)
		}
		return s.rename(a, field.Name, (*goisam.Table).RenameField, s.changed)
	case "d", "del":
		if index != nil {
			return s.dropIndex(a, index.Name)
		}
		return s.dropField(a, field.Name)
	case "l":
		if field == nil {
			return errors.New(tr("Only a field can refer to a table"))
		}
		return s.reference(a, *field)
	case "t":
		if field == nil || field.Kind != goisam.Int64 {
			return errors.New(tr("Only the int64 fields can be dates"))
		}
		if field.Serial {
			return errors.New(tr("A field that is numbered by itself cannot be a date"))
		}
		return s.toggleDate(a, *field)
	}
	return nil
}

// toggleDate changes what the file says of a field. The values do not change.
func (s *structureScreen) toggleDate(a *app, field goisam.Field) error {
	if err := s.change(a, func(t *goisam.Table) error { return t.SetTime(field.Name, !field.Time) }); err != nil {
		return err
	}
	if field.Time {
		return s.changed(a, field.Name, "No longer marked as a date: %s", clean(field.Name))
	}
	return s.changed(a, field.Name, "Marked as a date: %s", clean(field.Name))
}

// change does something with the table. In a form, it is called without showing
// that it lasts.
func (s *structureScreen) change(a *app, f func(t *goisam.Table) error) error {
	return a.db.Update(func(tx *goisam.Tx) error {
		t, err := tx.Table(s.table)
		if err != nil {
			return err
		}
		return f(t)
	})
}

// changed loads the table again, selects a field, and says what was done.
func (s *structureScreen) changed(a *app, name, format string, args ...any) error {
	delete(a.times, s.table) // the fields may be others
	if err := a.loadTop(); err != nil {
		return err
	}
	if i := fieldIndex(s.def, name); i >= 0 {
		s.list.sel = i
	}
	s.list.clamp(s.len())
	a.say(format, args...)
	return nil
}

// changedIndex is like changed for an index, which can have the name of a field.
func (s *structureScreen) changedIndex(a *app, name, format string, args ...any) error {
	if err := s.changed(a, "", format, args...); err != nil {
		return err
	}
	if i := slices.IndexFunc(s.def.Indexes, func(ix goisam.Index) bool { return ix.Name == name }); i >= 0 {
		s.list.sel = len(s.def.Fields) + i
	}
	return nil
}

func (s *structureScreen) addField(a *app) error {
	var name string
	title := tr("Add a field to %s", clean(s.table)) + "\n" + tr("The records that are already there take the value given here.")
	_, err := a.form(title, "", func(f *ginput.Form) {
		kind := ginput.NewSelect().WithPrompt(tr("Type: "))
		for _, k := range kinds {
			kind.WithOption(kindName(k), kindName(k))
		}
		f.Add("name", ginput.New(goisam.MaxName).WithPrompt(tr("Name: "))).WithRules("name", ginput.Required())
		f.AddSelect("kind", kind.WithDefault(kindName(goisam.String)))
		f.AddBool("null", ginput.NewBool().WithPrompt(tr("Can be NULL: ")))
		f.Add("value", ginput.New(1000).WithPrompt(tr("Value: ")))
		f.OnEnter("value", func(_ string, v map[string]string) {
			switch {
			case v["null"] == "true":
				f.SetStatus(tr("empty: NULL"), 0)
			case kindOf(v["kind"]) == goisam.Int64:
				f.SetStatus(tr("empty: 0. A date can also be written, like 2026-12-31"), 0)
			default:
				f.SetStatus(tr("empty: %s", format(zeroValue(kindOf(v["kind"])), false)), 0)
			}
		})
		f.OnExit("value", func(string, map[string]string) { f.ClearStatus() })
		f.OnSubmit(func(v map[string]string) error {
			name = v["name"]
			fd := goisam.Field{Name: name, Kind: kindOf(v["kind"]), Nullable: v["null"] == "true"}
			if v["value"] != "" {
				val, err := parse(fd.Kind, false, v["value"])
				if err != nil && fd.Kind == goisam.Int64 {
					if date, e := parse(fd.Kind, true, v["value"]); e == nil {
						val, err = date, nil
					}
				}
				if err != nil {
					return ginput.Invalid("value", firstUpper(err.Error()))
				}
				fd.Default = val
			} else if !fd.Nullable {
				fd.Default = zeroValue(fd.Kind)
			}
			return keepOpen("name", s.change(a, func(t *goisam.Table) error { return t.AddField(fd) }))
		})
	})
	if err != nil {
		return err
	}
	return s.changed(a, name, "Field added: %s", clean(name))
}

func (s *structureScreen) addIndex(a *app, selected *goisam.Field) error {
	title := tr("Add an index to %s", clean(s.table)) + "\n" +
		tr("Fields, separated by commas. After one: desc, from largest to smallest; text, ignoring case and accents.")
	first := ""
	if selected != nil {
		first = clean(selected.Name)
	}
	var ix goisam.Index
	_, err := a.form(title, "", func(f *ginput.Form) {
		f.Add("fields", ginput.New(500).WithPrompt(tr("Fields: ")).WithDefault(first)).WithRules("fields", ginput.Required())
		f.AddBool("unique", ginput.NewBool().WithPrompt(tr("Without repeated values: ")))
		f.Add("name", ginput.New(goisam.MaxName).WithPrompt(tr("Name of the index: ")))
		f.OnEnter("name", func(_ string, v map[string]string) {
			if v["name"] != "" {
				return
			}
			if fields, err := parseKey(s.def, v["fields"]); err == nil {
				var names []string
				for _, k := range fields {
					names = append(names, k.Name)
				}
				f.SetValue("name", strings.Join(names, "_"))
			}
		})
		f.WithRules("name", ginput.Required())
		f.OnSubmit(func(v map[string]string) error {
			fields, err := parseKey(s.def, v["fields"])
			if err != nil {
				return ginput.Invalid("fields", firstUpper(err.Error()))
			}
			ix = goisam.Index{Name: v["name"], Fields: fields, Unique: v["unique"] == "true"}
			if slices.ContainsFunc(s.def.Indexes, func(o goisam.Index) bool { return o.Name == ix.Name }) {
				return keepOpen("name", goisam.ErrIndexExists)
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	// It reads the whole table: it can take long.
	err = a.busy(tr("Making the index…"), true, func(ctx context.Context) error {
		return a.db.UpdateContext(ctx, func(tx *goisam.Tx) error {
			t, err := tx.Table(s.table)
			if err != nil {
				return err
			}
			return t.AddIndex(ix)
		})
	})
	if err != nil {
		return err
	}
	return s.changedIndex(a, ix.Name, "Index added: %s", clean(ix.Name))
}

// parseKey reads the fields of an index as keyText writes them.
func parseKey(d goisam.Def, s string) ([]goisam.KeyField, error) {
	var fields []goisam.KeyField
	for _, part := range strings.Split(s, ",") {
		// The name can have spaces, or end in one of these words.
		name, k := strings.TrimSpace(part), goisam.KeyField{}
		for fieldIndex(d, name) < 0 {
			if rest, ok := strings.CutSuffix(name, " desc"); ok && !k.Desc {
				name, k.Desc = strings.TrimSpace(rest), true
			} else if rest, ok := strings.CutSuffix(name, " text"); ok && !k.Text {
				name, k.Text = strings.TrimSpace(rest), true
			} else {
				return nil, errors.New(tr("the table has no field %q", name))
			}
		}
		k.Name = name
		fields = append(fields, k)
	}
	return fields, nil
}

func (s *structureScreen) rename(a *app, old string, do func(t *goisam.Table, old, name string) error,
	changed func(a *app, name, format string, args ...any) error) error {
	name := old
	title := tr("Rename %s", clean(old)) + "\n" + tr("The programs that use the table must use the new name.")
	err := a.askName(title, old, func(v string) error {
		name = v
		return s.change(a, func(t *goisam.Table) error { return do(t, old, v) })
	})
	if err != nil {
		return err
	}
	return changed(a, name, "Now it is called %s", clean(name))
}

func (s *structureScreen) dropIndex(a *app, name string) error {
	if err := a.ask("Delete the index %s?", clean(name)); err != nil {
		return err
	}
	if err := s.change(a, func(t *goisam.Table) error { return t.DropIndex(name) }); err != nil {
		return err
	}
	return s.changedIndex(a, "", "Index deleted: %s", clean(name))
}

func (s *structureScreen) dropField(a *app, name string) error {
	title := tr("Delete the field %s and its value in all the records", clean(name)) + "\n" + tr("This cannot be undone.")
	if err := a.confirmName(title, name); err != nil {
		return err
	}
	if err := s.change(a, func(t *goisam.Table) error { return t.DropField(name) }); err != nil {
		return err
	}
	return s.changed(a, "", "Field deleted: %s", clean(name))
}

// startsKey tells whether the primary key or an index begins with the field.
func (s *structureScreen) startsKey(name string) bool {
	return s.def.Key[0].Name == name ||
		slices.ContainsFunc(s.def.Indexes, func(ix goisam.Index) bool { return ix.Fields[0].Name == name })
}

func (s *structureScreen) reference(a *app, field goisam.Field) error {
	var names []string
	err := a.view(func(tx *goisam.Tx) (err error) {
		names, err = tx.Tables()
		return err
	})
	if err != nil {
		return err
	}
	title := tr("Reference of the field %s", clean(field.Name)) + "\n" +
		tr("Its values will have to be the key of a record of the other table. It needs an index that begins with the field.")
	_, err = a.form(title, "", func(f *ginput.Form) {
		table := ginput.NewSelect().WithPrompt(tr("Table: ")).WithOption("", tr("none")).WithList(0)
		for _, n := range names {
			table.WithOption(n, clean(n))
		}
		f.AddSelect("table", table.WithDefault(field.Ref))
		f.AddBool("cascade", ginput.NewBool().WithDefault(field.Cascade).WithPrompt(tr("Delete it with the other record: ")))
		f.OnSubmit(func(v map[string]string) error {
			if v["table"] != "" && !s.startsKey(field.Name) {
				return ginput.Invalid("table", tr("First add an index that begins with this field"))
			}
			return keepOpen("table", s.change(a, func(t *goisam.Table) error {
				if field.Ref != "" {
					if err := t.DropRef(field.Name); err != nil {
						return err
					}
				}
				if v["table"] == "" {
					return nil
				}
				return t.AddRef(field.Name, v["table"], v["cascade"] == "true")
			}))
		})
	})
	if err != nil {
		return err
	}
	return s.changed(a, field.Name, "Reference changed")
}
