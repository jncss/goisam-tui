package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// textsInCode returns the texts that the code shows: those given to the
// functions that translate them, and those in the lists.
func textsInCode(t *testing.T) map[string]bool {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0) //nolint:staticcheck // there are no build tags
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{usage: true}
	for _, e := range knownErrors {
		found[e.text] = true
	}
	for _, o := range operators {
		if strings.Contains(o, " ") || o == opContains {
			found[o] = true
		}
	}
	first := map[string]int{"tr": 0, "say": 0, "ask": 0, "changed": 2, "changedIndex": 2}
	for name, f := range pkgs["main"].Files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn := ""
			switch x := call.Fun.(type) {
			case *ast.Ident:
				fn = x.Name
			case *ast.SelectorExpr:
				fn = x.Sel.Name
			}
			i, ok := first[fn]
			if !ok || i >= len(call.Args) {
				return true
			}
			if lit, ok := call.Args[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				s, _ := strconv.Unquote(lit.Value)
				found[s] = true
			} else if id, isIdent := call.Args[i].(*ast.Ident); !isIdent || id.Name != "format" {
				t.Errorf("%s: %s must be called with a literal text, so that this test sees it", fset.Position(call.Pos()), fn)
			}
			return true
		})
	}
	return found
}

func TestTranslations(t *testing.T) {
	code := textsInCode(t)
	verbs := regexp.MustCompile(`%[a-z]`)
	for lang, texts := range languages {
		if lang == "en" {
			continue
		}
		for s := range code {
			tx, ok := texts[s]
			if !ok {
				t.Errorf("%s: missing %q", lang, s)
			} else if a, b := verbs.FindAllString(s, -1), verbs.FindAllString(tx, -1); strings.Join(a, "") != strings.Join(b, "") {
				t.Errorf("%s: %q has other values than %q", lang, tx, s)
			}
		}
		for s := range texts {
			if !code[s] {
				t.Errorf("%s: %q is not used", lang, s)
			}
		}
	}
}

func TestEnvironmentLanguage(t *testing.T) {
	for _, c := range []struct{ all, lang, want string }{
		{"", "ca_ES.UTF-8", "ca"}, {"", "ca", "ca"}, {"", "en_US.UTF-8", "en"}, {"", "fr_FR", "en"},
		{"C.UTF-8", "ca_ES", "en"}, {"ca_AD", "en_US", "ca"}, {"", "", "en"},
	} {
		t.Setenv("LC_ALL", c.all)
		t.Setenv("LC_MESSAGES", "")
		t.Setenv("LANG", c.lang)
		if got := environmentLanguage(); got != c.want {
			t.Errorf("LC_ALL=%q LANG=%q: %s, want %s", c.all, c.lang, got, c.want)
		}
	}
}
