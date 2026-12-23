package main

import "strings"

// style is what a text is for. How it looks depends on the colours that there are.
type style uint8

const (
	normal style = iota
	strong
	faint
	frame // lines that separate

	bar     // the first row
	barHere // in it, where the user is
	barNote // in it, what has to be noticed

	heading
	header    // of the columns
	headerSel // of the selected column
	label     // the name of a value

	selected     // the row or the item
	selectedCell // the value, in the selected row
	selectedNote // what is less important, in it

	number
	date
	boolean
	rawBytes
	link

	keyCap
	success
	failure
	question
	styleCount
)

// colorMode is how many colours the terminal has.
type colorMode uint8

const (
	noColors colorMode = iota
	basicColors
	manyColors
)

// colors is only set when the program starts.
var colors = noColors

// looks has the codes of each style: without colours, with the 16 of the theme of
// the terminal, and with 256. Without a background of their own, the colours have
// to be readable both on black and on white.
var looks = [styleCount][3]string{
	strong: {"1", "1", "1"},
	faint:  {"2", "2", "2"},
	frame:  {"2", "2", "38;5;67"},

	bar:     {"7", "44;37", "48;5;24;38;5;152"},
	barHere: {"1;7", "1;44;97", "1;48;5;24;38;5;231"},
	barNote: {"7", "1;44;93", "1;48;5;24;38;5;222"},

	heading:   {"1", "1;36", "1;38;5;32"},
	header:    {"1;4", "1;4;36", "1;4;38;5;32"},
	headerSel: {"1;4;7", "1;4;7;36", "1;48;5;32;38;5;231"},
	label:     {"1", "36", "38;5;32"},

	selected:     {"7", "46;30", "48;5;31;38;5;231"},
	selectedCell: {"1;7", "1;43;30", "1;48;5;222;38;5;16"},
	selectedNote: {"2;7", "46;30", "48;5;31;38;5;195"},

	number:   {"", "36", "38;5;37"},
	date:     {"", "35", "38;5;134"},
	boolean:  {"", "33", "38;5;172"},
	rawBytes: {"", "2", "38;5;102"},
	link:     {"", "36", "38;5;67"},

	keyCap:   {"1", "1;33", "1;38;5;172"},
	success:  {"1", "1;32", "1;38;5;35"},
	failure:  {"1", "1;31", "1;38;5;167"},
	question: {"1", "1;33", "1;38;5;172"},
}

func (s style) sgr() string {
	code := looks[s][colors]
	if code == "" {
		return "\033[0m"
	}
	return "\033[0;" + code + "m"
}

// environmentColors tells how many colours to use. NO_COLOR is explained in
// no-color.org.
func environmentColors(getenv func(string) string) colorMode {
	name := getenv("TERM")
	switch {
	case getenv("NO_COLOR") != "" || name == "dumb":
		return noColors
	case strings.Contains(name, "256") || strings.Contains(name, "direct") || getenv("COLORTERM") != "" || getenv("WT_SESSION") != "":
		return manyColors
	}
	return basicColors
}
