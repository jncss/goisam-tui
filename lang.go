package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/jncss/ginput"
)

// texts are the translations of the current language, or nil in English.
var texts map[string]string

var languages = map[string]map[string]string{"en": nil, "ca": catalan}

func setLanguage(name string) bool {
	t, ok := languages[name]
	if ok {
		texts = t
	}
	return ok
}

// environmentLanguage returns the language of the system, if there is a
// translation, or English.
func environmentLanguage() string {
	for _, v := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if s := os.Getenv(v); s != "" {
			lang, _, _ := strings.Cut(strings.ToLower(s), "_")
			lang, _, _ = strings.Cut(lang, ".")
			if _, ok := languages[lang]; ok {
				return lang
			}
			break
		}
	}
	return "en"
}

// translate returns a text in the current language.
func translate(s string) string {
	if t, ok := texts[s]; ok {
		return t
	}
	return s
}

// tr is translate for the texts with values.
func tr(format string, args ...any) string {
	if len(args) == 0 {
		return translate(format)
	}
	return fmt.Sprintf(translate(format), args...)
}

func formMessages() ginput.Messages {
	return ginput.Messages{
		Required: tr("This field is required"),
		File:     tr("The file does not exist"),
		Folder:   tr("The folder does not exist"),
		Discard:  tr("There are changes: press Esc again to discard them"),
		Yes:      tr("Yes"),
		No:       tr("No"),
	}
}
