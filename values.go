package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jncss/goisam"
)

const (
	null       = "NULL"
	timeLayout = "2006-01-02 15:04:05.999999"
)

// timeLayouts are the ways to write a date, always in UTC. The seconds can have
// decimals.
var timeLayouts = []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"}

// format returns a value to be shown in one line.
func format(v any, isTime bool) string {
	switch x := v.(type) {
	case nil:
		return null
	case int64:
		if isTime {
			return time.UnixMicro(x).UTC().Format(timeLayout)
		}
	case []byte:
		return "0x" + hex.EncodeToString(x)
	case string:
		if x == "" || x == null { // so that it is not mistaken for a NULL or for nothing
			return strconv.Quote(x)
		}
		return clean(x)
	}
	return fmt.Sprint(v)
}

// styleOf returns the colour of a value.
func styleOf(v any, isTime bool) style {
	switch v.(type) {
	case nil:
		return faint
	case int64, uint64, float64:
		if isTime {
			return date
		}
		return number
	case bool:
		return boolean
	case []byte:
		return rawBytes
	}
	return normal
}

func plain(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// clean writes as \n or \x1b the characters that would break the screen or that
// the terminal could take as commands.
func clean(s string) string {
	if plain(s) {
		return s
	}
	return escape(s, false)
}

// escape writes the characters that cannot be shown as in Go. With backslash,
// also the backslashes, so that unescape gives back exactly s.
func escape(s string, backslash bool) string {
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case r == '\\' && backslash:
			b.WriteString(`\\`)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
		}
		s = s[n:]
	}
	return b.String()
}

func unescape(s string) (string, error) {
	var b strings.Builder
	for len(s) > 0 {
		if s[0] != '\\' {
			b.WriteByte(s[0])
			s = s[1:]
			continue
		}
		r, multibyte, tail, err := strconv.UnquoteChar(s, 0)
		if err != nil {
			return "", errors.New(tr(`write \\ for a backslash and \n for a new line`))
		}
		if multibyte {
			b.WriteRune(r)
		} else {
			b.WriteByte(byte(r))
		}
		s = tail
	}
	return b.String(), nil
}

// parse reads a value as format writes it, except for the strings, which are
// taken as they are.
func parse(kind goisam.Kind, isTime bool, s string) (v any, err error) {
	if kind == goisam.String {
		return s, nil
	}
	s = strings.TrimSpace(s)
	switch kind {
	case goisam.Int64:
		if isTime {
			for _, l := range timeLayouts {
				if t, err := time.Parse(l, s); err == nil {
					return t.UnixMicro(), nil
				}
			}
			return nil, errors.New(tr("the date must be like 2026-12-31 or 2026-12-31 23:59:59"))
		}
		v, err = strconv.ParseInt(s, 10, 64)
	case goisam.Uint64:
		v, err = strconv.ParseUint(s, 10, 64)
	case goisam.Float64:
		v, err = strconv.ParseFloat(s, 64)
	case goisam.Bool:
		v, err = strconv.ParseBool(s)
	case goisam.Bytes:
		v, err = hex.DecodeString(strings.TrimPrefix(s, "0x"))
	}
	if err != nil {
		return nil, errors.New(tr("it is not a valid %s", kindName(kind)))
	}
	return v, nil
}

func kindName(k goisam.Kind) string { return k.String() }

func zeroValue(k goisam.Kind) any {
	switch k {
	case goisam.Int64:
		return int64(0)
	case goisam.Uint64:
		return uint64(0)
	case goisam.Float64:
		return 0.0
	case goisam.Bool:
		return false
	case goisam.Bytes:
		return []byte{}
	}
	return ""
}

func same(a, b any) bool {
	switch x := a.(type) {
	case []byte:
		y, ok := b.([]byte)
		return ok && bytes.Equal(x, y)
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	}
	if _, ok := b.([]byte); ok {
		return false
	}
	return a == b
}

func sameRow(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !same(a[i], b[i]) {
			return false
		}
	}
	return true
}

var (
	zeroTime = time.Time{}.UnixMicro()
	minDate  = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	maxDate  = time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
)

// isDate tells whether an int64 looks like a time.Time, with the same rule as the
// goisam tool: the zero one, or one between 1900 and 2200 that is not a small
// number.
func isDate(v int64) bool {
	const small = 1e11 // a little more than a day, in microseconds
	return v == zeroTime || v >= minDate && v < maxDate && (v > small || v < -small)
}
