package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/jncss/goisam"
)

// The operators of a condition.
const (
	opEqual    = "="
	opNot      = "≠"
	opContains = "contains"
	opPrefix   = "starts with"
	opLess     = "<"
	opLessEq   = "≤"
	opMore     = ">"
	opMoreEq   = "≥"
	opNull     = "is NULL"
	opNotNull  = "is not NULL"
)

var operators = []string{opEqual, opNot, opContains, opPrefix, opLess, opLessEq, opMore, opMoreEq, opNull, opNotNull}

// noDeadline is for counting all the records, however long it takes.
var noDeadline = time.Now().AddDate(100, 0, 0)

// cond is a condition on a field. Texts are compared exactly, except with
// opContains and opPrefix, which ignore case and accents.
type cond struct {
	field string
	op    string
	val   any    // for the operators that compare
	text  string // folded, for opContains and opPrefix
	shown string // the value as it was written
}

func (c cond) String() string {
	s := clean(c.field) + " " + translate(c.op)
	if c.op != opNull && c.op != opNotNull {
		s += " " + c.shown
	}
	return s
}

// view is a table seen in some order and with some conditions.
type view struct {
	table   string
	index   string // "" = primary key
	auto    bool   // the order has not been chosen: it can be any that finds the records faster
	reverse bool
	conds   []cond
}

// record is a record and its place in the order of the view.
type record struct {
	pos []any
	row []any
}

// reader reads the records of a view within a transaction.
type reader struct {
	v      view
	t      *goisam.Table
	def    goisam.Def
	times  []bool
	fields []int // of each condition
	index  string
	prefix []any // the first values of the index, which all the records have
}

func newReader(tx *goisam.Tx, v view, times []bool) (*reader, error) {
	t, err := tx.Table(v.table)
	if err != nil {
		return nil, err
	}
	def, err := t.Def()
	if err != nil {
		return nil, err
	}
	r := &reader{v: v, t: t, def: def, times: times, index: v.index}
	equal := map[string]any{}
	for _, c := range v.conds {
		i := fieldIndex(def, c.field)
		if i < 0 {
			return nil, goisam.ErrSchema
		}
		r.fields = append(r.fields, i)
		if c.op == opEqual {
			equal[c.field] = c.val
		}
	}
	r.prefix = leading(def.Key, equal)
	if v.index != "" || v.auto {
		if v.index != "" {
			r.prefix = nil
		}
		for _, ix := range def.Indexes {
			if ix.Name == v.index {
				r.prefix = leading(ix.Fields, equal)
			} else if p := leading(ix.Fields, equal); v.auto && len(p) > len(r.prefix) {
				r.index, r.prefix = ix.Name, p
			}
		}
	}
	return r, nil
}

func fieldIndex(d goisam.Def, name string) int {
	return slices.IndexFunc(d.Fields, func(f goisam.Field) bool { return f.Name == name })
}

// leading returns the known values of the first fields of a key.
func leading(key []goisam.KeyField, equal map[string]any) (vals []any) {
	for _, k := range key {
		v, ok := equal[k.Name]
		if !ok {
			break
		}
		vals = append(vals, v)
	}
	return vals
}

// key returns the values of the primary key of a record.
func key(d goisam.Def, row []any) []any {
	var pk []any
	for _, k := range d.Key {
		pk = append(pk, row[fieldIndex(d, k.Name)])
	}
	return pk
}

// position returns the place of a record in the order of the view.
func (r *reader) position(row []any) []any {
	var pos []any
	for _, ix := range r.def.Indexes {
		if ix.Name == r.index {
			for _, k := range ix.Fields {
				pos = append(pos, row[fieldIndex(r.def, k.Name)])
			}
		}
	}
	return append(pos, key(r.def, row)...)
}

// read returns up to n records from a place (nil = from the end of that side),
// forward or backward in the order of the view. With inclusive, also the one
// that is exactly there.
func (r *reader) read(from []any, forward, inclusive bool, n int) ([]record, error) {
	c, err := r.t.Cursor(r.index)
	if err != nil {
		return nil, err
	}
	up := forward != r.v.reverse
	start := from
	if from == nil {
		start, inclusive = r.prefix, true
	}
	seek := map[[2]bool]func(...any) bool{
		{true, true}: c.Seek, {true, false}: c.SeekGT, {false, true}: c.SeekLE, {false, false}: c.SeekLT,
	}[[2]bool{up, inclusive}]
	next := c.Prev
	if up {
		next = c.Next
	}
	var recs []record
	for ok := seek(start...); ok && len(recs) < n && c.Matches(r.prefix...); ok = next() {
		row, err := c.Row()
		if err != nil {
			return nil, err
		}
		if !r.matches(row) {
			continue
		}
		pos, err := c.Key()
		if err != nil {
			return nil, err
		}
		recs = append(recs, record{pos, row})
	}
	return recs, c.Err()
}

// count counts the records, until some time. exact is false if there are more.
func (r *reader) count(deadline time.Time) (n int, exact bool, err error) {
	c, err := r.t.Cursor(r.index)
	if err != nil {
		return 0, false, err
	}
	i := 0
	for ok := c.Seek(r.prefix...); ok && c.Matches(r.prefix...); ok = c.Next() {
		if len(r.v.conds) > 0 {
			row, err := c.Row()
			if err != nil {
				return 0, false, err
			}
			if !r.matches(row) {
				n--
			}
		}
		n++
		if i++; i%256 == 0 && time.Now().After(deadline) {
			return n, false, nil
		}
	}
	return n, true, c.Err()
}

func (r *reader) matches(row []any) bool {
	for i, c := range r.v.conds {
		v := row[r.fields[i]]
		switch c.op {
		case opNull, opNotNull:
			if (v == nil) != (c.op == opNull) {
				return false
			}
			continue
		case opNot:
			if v != nil && compare(v, c.val) == 0 {
				return false
			}
			continue
		}
		if v == nil {
			return false
		}
		ok := false
		switch c.op {
		case opContains, opPrefix:
			text, isText := v.(string)
			if !isText {
				text = format(v, r.times != nil && r.times[r.fields[i]])
			}
			text = goisam.Fold(text)
			ok = c.op == opContains && strings.Contains(text, c.text) || c.op == opPrefix && strings.HasPrefix(text, c.text)
		case opEqual:
			ok = compare(v, c.val) == 0
		case opLess:
			ok = compare(v, c.val) < 0
		case opLessEq:
			ok = compare(v, c.val) <= 0
		case opMore:
			ok = compare(v, c.val) > 0
		case opMoreEq:
			ok = compare(v, c.val) >= 0
		}
		if !ok {
			return false
		}
	}
	return true
}

// compare compares two values of the same field, which are not NULL.
func compare(a, b any) int {
	switch x := a.(type) {
	case int64:
		return cmp.Compare(x, b.(int64))
	case uint64:
		return cmp.Compare(x, b.(uint64))
	case float64:
		return cmp.Compare(x, b.(float64))
	case string:
		return cmp.Compare(x, b.(string))
	case []byte:
		return slices.Compare(x, b.([]byte))
	case bool:
		y := b.(bool)
		if x == y {
			return 0
		} else if x {
			return 1
		}
		return -1
	}
	return 0
}

// timeFields tells which fields of a table are dates: goisam stores a time.Time as
// an int64. If the definition does not say so, because it is from before
// Field.Time or no Go struct made the field, it is guessed from some records.
func timeFields(t *goisam.Table, d goisam.Def) ([]bool, error) {
	const sample = 200
	seen, other := make([]bool, len(d.Fields)), make([]bool, len(d.Fields))
	c, err := t.Cursor("")
	if err != nil {
		return nil, err
	}
	look := func(ok bool, next func() bool) error {
		for n := 0; ok && n < sample; n++ {
			row, err := c.Row()
			if err != nil {
				return err
			}
			for i, v := range row {
				if x, isInt := v.(int64); isInt {
					seen[i] = true
					other[i] = other[i] || !isDate(x)
				}
			}
			ok = next()
		}
		return c.Err()
	}
	if err := look(c.First(), c.Next); err != nil {
		return nil, err
	}
	if err := look(c.Last(), c.Prev); err != nil {
		return nil, err
	}
	times := make([]bool, len(d.Fields))
	for i, f := range d.Fields {
		times[i] = f.Time || seen[i] && !other[i] && !f.Serial && f.Ref == ""
	}
	return times, nil
}
