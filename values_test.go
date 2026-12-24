package main

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/jncss/goisam"
)

// What a form shows, read again, must be exactly what there was.
func TestTextRoundTrip(t *testing.T) {
	texts := []string{"", `""`, `"`, "NULL", " two  spaces ", `C:\new`, "a\nb", "a\\n\nb", "tab\t", "\x1b[31m", "\xff\xfe", "日本\n", "é\u0301", "\u202e", `\x22\x22`, "a\u00a0b"}
	for _, nullable := range []bool{false, true} {
		check := func(kind goisam.Kind, v any, isTime bool) {
			t.Helper()
			f := goisam.Field{Name: "f", Kind: kind, Nullable: nullable}
			tx := toText(f, v, isTime)
			if !plain(tx.text) {
				t.Errorf("%q is written with control characters: %q", v, tx.text)
			}
			got, err := fromText(f, tx.text, tx.escaped, isTime)
			if err != nil || !same(got, v) {
				t.Errorf("%v %#v (nullable %v): written %q, read %#v, %v", kind, v, nullable, tx.text, got, err)
			}
		}
		for _, s := range texts {
			check(goisam.String, s, false)
		}
		for _, n := range []int64{0, -1, math.MinInt64, math.MaxInt64} {
			check(goisam.Int64, n, false)
		}
		for _, n := range []int64{0, 1, 1767225600123456, zeroTime, -1500000} {
			check(goisam.Int64, n, true)
		}
		for _, n := range []float64{0, 0.1, -1e300, 5e-324, math.Inf(1), math.Copysign(0, -1)} {
			check(goisam.Float64, n, false)
		}
		check(goisam.Uint64, uint64(math.MaxUint64), false)
		check(goisam.Bool, true, false)
		check(goisam.Bytes, []byte{0, 255}, false)
		check(goisam.Bytes, []byte{}, false)
		if nullable {
			check(goisam.String, nil, false)
			check(goisam.Int64, nil, false)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, c := range []struct {
		kind   goisam.Kind
		isTime bool
		text   string
	}{
		{goisam.Int64, false, ""}, {goisam.Int64, false, "9223372036854775808"}, {goisam.Uint64, false, "-1"},
		{goisam.Int64, true, "2026-02-30"}, {goisam.Float64, false, "1,5"}, {goisam.Bytes, false, "0x123"}, {goisam.Bool, false, "maybe"},
	} {
		if v, err := fromText(goisam.Field{Kind: c.kind}, c.text, false, c.isTime); err == nil {
			t.Errorf("%v %q: accepted as %v", c.kind, c.text, v)
		}
	}
	if _, err := fromText(goisam.Field{Kind: goisam.String}, `a\q`, true, false); err == nil {
		t.Error(`a\q: accepted`)
	}
}

func TestParseKey(t *testing.T) {
	d := goisam.Def{Fields: []goisam.Field{{Name: "city"}, {Name: "name"}, {Name: "sort desc"}, {Name: "a b"}}}
	for _, c := range []struct {
		text string
		want []goisam.KeyField
	}{
		{"city", []goisam.KeyField{{Name: "city"}}},
		{" city desc , name  text", []goisam.KeyField{{Name: "city", Desc: true}, {Name: "name", Text: true}}},
		{"name text desc", []goisam.KeyField{{Name: "name", Text: true, Desc: true}}},
		{"sort desc, sort desc desc, a b", []goisam.KeyField{{Name: "sort desc"}, {Name: "sort desc", Desc: true}, {Name: "a b"}}},
		{"other", nil}, {"city,", nil}, {"", nil}, {"city desc desc", nil},
	} {
		got, err := parseKey(d, c.text)
		if !slices.Equal(got, c.want) || (err != nil) != (c.want == nil) {
			t.Errorf("%q: %v, %v; want %v", c.text, got, err, c.want)
		}
		if err == nil {
			if again, err := parseKey(d, keyText(got)); err != nil || !slices.Equal(again, got) {
				t.Errorf("%q written as %q: %v, %v", c.text, keyText(got), again, err)
			}
		}
	}
}

func TestTimeFields(t *testing.T) {
	const date = int64(1767225600000000)
	def := goisam.Def{Name: "items", Key: []goisam.KeyField{{Name: "id"}}, Fields: []goisam.Field{
		{Name: "id", Kind: goisam.Int64, Serial: true}, {Name: "date", Kind: goisam.Int64, Nullable: true},
		{Name: "mixed", Kind: goisam.Int64}, {Name: "empty", Kind: goisam.Int64, Nullable: true}, {Name: "text", Kind: goisam.String},
		// The file tells that these are dates, whatever their values.
		{Name: "marked", Kind: goisam.Int64, Time: true}, {Name: "marked empty", Kind: goisam.Int64, Nullable: true, Time: true}}}
	a := memoryApp(t, 20, def, []any{nil, nil, date, nil, "x", 7, nil}, []any{nil, date, 7, nil, "x", date, nil}, []any{nil, zeroTime, date, nil, "x", 0, nil})
	s := newRecordsScreen(view{table: "items"})
	if err := a.push(s); err != nil {
		t.Fatal(err)
	}
	if want := []bool{false, true, false, false, false, true, true}; !slices.Equal(s.times, want) {
		t.Errorf("dates: %v, want %v", s.times, want)
	}
}

func TestCanvas(t *testing.T) {
	c := newCanvas(6, 1)
	c.put(0, 0, 0, "a\x1b日e\u0301本本")
	var b strings.Builder
	c.flush(&b, nil)
	if want := "a日e\u0301本"; !strings.HasSuffix(b.String(), want) { // the last one does not fit
		t.Errorf("drawn %q, want %q at the end", b.String(), want)
	}
	b.Reset()
	c.flush(&b, c)
	if b.Len() > 0 {
		t.Errorf("drawn again without changes: %q", b.String())
	}
	if got := shorten("日本語", 5); got != "日本…" {
		t.Errorf("shorten: %q", got)
	}
	for _, n := range []int{1, 2, 5, 80} {
		text := "one two 日本語 three"
		for name, f := range map[string]func(string, int) []string{"wrap": wrap, "wrapWords": wrapWords} {
			lines := f(text, n)
			if strings.Join(lines, "") != text {
				t.Errorf("%s in %d columns: %q", name, n, lines)
			}
			for _, l := range lines {
				if textWidth(l) > max(n, 2) {
					t.Errorf("%s in %d columns: %q is too long", name, n, l)
				}
			}
		}
	}
}

func TestDecodeKey(t *testing.T) {
	for in, want := range map[string]string{
		"a": "a", "è": "è", "\r": "enter", "\x03": "esc", "\x7f": "backspace", "\x01": "",
		"\x1b[A": "up", "\x1bOB": "down", "\x1b[5~": "pgup", "\x1b[3~": "del", "\x1b[1;5C": "", "\x1bOP": "f1", "\x1b[[A": "f1", "\x1ba": "",
	} {
		for n := 1; n < len(in); n++ {
			if key, complete := decodeKey([]byte(in[:n])); complete {
				t.Errorf("%q: %q is taken as the key %q", in, in[:n], key)
			}
		}
		if key, complete := decodeKey([]byte(in)); !complete || key != want {
			t.Errorf("%q: %q, %v; want %q", in, key, complete, want)
		}
	}
}
