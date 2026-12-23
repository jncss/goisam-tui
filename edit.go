package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jncss/ginput"
	"github.com/jncss/goisam"
)

// maxEdited is how many characters a value can have to be edited.
const maxEdited = 50_000

// fieldText is a value as it is written in a form.
type fieldText struct {
	text    string
	escaped bool // it has \n and the like
}

// emptyString is how an empty string is written in a field that can be NULL,
// where nothing at all is NULL.
const emptyString = `""`

func toText(f goisam.Field, v any, isTime bool) fieldText {
	s, ok := v.(string)
	switch {
	case v == nil:
		return fieldText{}
	case !ok:
		return fieldText{text: format(v, isTime)}
	case f.Nullable && s == "":
		return fieldText{text: emptyString}
	case f.Nullable && s == emptyString:
		return fieldText{`\x22\x22`, true}
	case !plain(s):
		return fieldText{escape(s, true), true}
	}
	return fieldText{text: s}
}

// fromText is the opposite of toText. escaped is that of the text that the field
// had at the start.
func fromText(f goisam.Field, s string, escaped, isTime bool) (any, error) {
	if f.Nullable {
		if s == "" {
			return nil, nil
		}
		if f.Kind == goisam.String && s == emptyString {
			return "", nil
		}
	}
	if f.Kind == goisam.String && escaped {
		return unescape(s)
	}
	if strings.TrimSpace(s) == "" && f.Kind != goisam.String && f.Kind != goisam.Bytes {
		return nil, errors.New(tr("a value is needed"))
	}
	return parse(f.Kind, isTime, s)
}

// describe tells how to fill in a field.
func describe(f goisam.Field, isTime, escaped, inserting bool) string {
	kind := kindName(f.Kind)
	if isTime {
		kind = tr("date in UTC, like 2026-12-31 23:59:59")
	} else if f.Kind == goisam.Bytes {
		kind = tr("bytes in hexadecimal")
	}
	parts := []string{kind}
	if f.Serial && inserting {
		parts = append(parts, tr("empty: the next number"))
	}
	if f.Nullable && f.Kind == goisam.String {
		parts = append(parts, tr(`empty: NULL; "" is an empty text`))
	} else if f.Nullable {
		parts = append(parts, tr("empty: NULL"))
	}
	if escaped {
		parts = append(parts, tr(`\n is a new line, and \\ a backslash`))
	}
	if f.Ref != "" {
		parts = append(parts, tr("refers to %s", clean(f.Ref)))
	}
	return strings.Join(parts, "  ·  ")
}

// editRecord shows a form to edit a record, or to add one if old is nil; then
// like, if there is one, gives the first values. It returns its primary key.
func editRecord(a *app, table string, old, like []any) (pk []any, err error) {
	var def goisam.Def
	err = a.view(func(tx *goisam.Tx) error {
		t, err := tx.Table(table)
		if err != nil {
			return err
		}
		if def, err = t.Def(); err != nil || old == nil {
			return err
		}
		return unchanged(t, def, old)
	})
	if err != nil {
		return nil, err
	}
	times := a.times[table]
	if len(times) != len(def.Fields) {
		times = make([]bool, len(def.Fields))
	}
	first := old
	if old == nil && len(like) == len(def.Fields) {
		first = like
	}

	inKey := func(f goisam.Field) bool {
		for _, k := range def.Key {
			if k.Name == f.Name {
				return true
			}
		}
		return false
	}
	start := make([]any, len(def.Fields)) // the values that the form shows
	texts := make([]fieldText, len(def.Fields))
	fixed := make([]bool, len(def.Fields)) // they cannot be changed
	name, editable := 0, false
	for i, f := range def.Fields {
		switch {
		case first != nil && !(old == nil && f.Serial):
			start[i] = first[i]
		case first == nil && f.Default != nil:
			start[i] = f.Default
		}
		texts[i] = toText(f, start[i], times[i])
		// The number of a new record is given by the database, so the form starts in
		// the first field that has to be filled in.
		fixed[i] = old != nil && inKey(f) || old == nil && f.Serial && len(def.Fields) > 1 || utf8.RuneCountInString(texts[i].text) > maxEdited
		editable = editable || !fixed[i]
		name = max(name, textWidth(clean(f.Name)))
	}
	if !editable {
		return nil, errors.New(tr("There is nothing to edit: all the fields are in the key"))
	}

	title := tr("Edit a record of %s", clean(table))
	if old == nil {
		title = tr("Add a record to %s", clean(table))
	}
	_, err = a.form(title, tr("Ctrl-S: save"), func(form *ginput.Form) {
		form.WithSubmitKey('S' - 'A' + 1)
		for i, f := range def.Fields {
			id, prompt := strconv.Itoa(i), pad(shorten(clean(f.Name), 30), min(name, 30), false)+"  "
			if fixed[i] {
				text := shorten(clean(texts[i].text), 60)
				if old == nil && f.Serial {
					text = tr("(the next number)")
				} else if old == nil || !inKey(f) {
					text += "  " + tr("(too long to edit it here)")
				}
				form.AddLabel(id, ginput.NewLabel(prompt, text).WithLabelColor(ginput.Color(label.sgr())))
				continue
			}
			if f.Kind == goisam.Bool {
				s := ginput.NewSelect().WithPrompt(prompt)
				if f.Nullable {
					s.WithOption("", null)
				}
				s.WithOption("false", "false").WithOption("true", "true")
				form.AddSelect(id, s.WithDefault(texts[i].text))
			} else {
				form.Add(id, textInput(f, times[i], texts[i]).WithPrompt(prompt))
			}
			help := describe(f, times[i], texts[i].escaped, old == nil)
			form.OnEnter(id, func(string, map[string]string) { form.SetStatus(help, 0) })
		}
		form.OnSubmit(func(v map[string]string) error {
			row := make([]any, len(def.Fields))
			for i, f := range def.Fields {
				text := v[strconv.Itoa(i)]
				// What has not been touched stays exactly as it was.
				if fixed[i] || start[i] != nil && text == texts[i].text {
					row[i] = start[i]
					continue
				}
				if f.Serial && text == "" && old == nil {
					continue
				}
				val, err := fromText(f, text, texts[i].escaped, times[i])
				if err != nil {
					return ginput.Invalid(strconv.Itoa(i), firstUpper(err.Error()))
				}
				row[i] = val
			}
			err := a.db.Update(func(tx *goisam.Tx) error {
				pk, err = saveRecord(tx, def, old, row)
				return err
			})
			field := ""
			var c *goisam.ConflictError
			if errors.As(err, &c) && c.Table == table && len(c.Fields) > 0 && !errors.Is(err, goisam.ErrInUse) {
				field = strconv.Itoa(fieldIndex(def, c.Fields[0]))
			}
			return keepOpen(field, err)
		})
	})
	return pk, err
}

// saveRecord updates a record, or inserts it if old is nil, and returns its
// primary key.
func saveRecord(tx *goisam.Tx, def goisam.Def, old, row []any) ([]any, error) {
	t, err := tx.Table(def.Name)
	if err != nil {
		return nil, err
	}
	now, err := t.Def()
	if err != nil {
		return nil, err
	}
	if !sameFields(now, def) {
		return nil, errors.New(tr("Another program has changed the fields of the table"))
	}
	if old != nil {
		if err := unchanged(t, def, old); err != nil {
			return nil, err
		}
		return key(def, row), t.Update(row...)
	}
	for i, f := range def.Fields {
		if f.Serial {
			n, err := t.InsertSerial(row...)
			row[i] = n
			return key(def, row), err
		}
	}
	return key(def, row), t.Insert(row...)
}

func textInput(f goisam.Field, isTime bool, t fieldText) *ginput.Input {
	size := max(4000, 2*utf8.RuneCountInString(t.text))
	var valid func(rune, []rune) bool
	switch f.Kind {
	case goisam.Int64:
		size, valid = 20, ginput.ValidInteger()
		if isTime {
			size, valid = len(timeLayout), ginput.ValidAllowRunes("0123456789-: .T")
		}
	case goisam.Uint64:
		size, valid = len(fmt.Sprint(uint64(math.MaxUint64))), ginput.ValidDigits
	case goisam.Float64:
		size, valid = 30, ginput.ValidAllowRunes("0123456789+-.eEInfNa")
	case goisam.Bytes:
		valid = ginput.ValidAny(ginput.ValidHex, ginput.ValidAllowRunes("x"))
	}
	in := ginput.New(size).WithDefault(t.text)
	if valid != nil {
		in.WithValidator(valid)
	}
	return in
}
