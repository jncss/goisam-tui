package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jncss/goisam"
)

// stopAfter is a context that ends after having been looked at some times.
type stopAfter struct {
	context.Context
	left int
}

func (c *stopAfter) Err() error {
	if c.left == 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

// Wherever it is stopped, also while it checks the copy, compact leaves no file.
func TestCompactStopped(t *testing.T) {
	a := memoryApp(t, 20, itemsDef, []any{nil, int64(1), "a"}, []any{nil, nil, "b"})
	dir := t.TempDir()
	path := filepath.Join(dir, "new.db")
	for n := 0; ; n++ {
		_, err := compact(&stopAfter{context.Background(), n}, a.db, path)
		if err == nil {
			if n < 3 {
				t.Errorf("it has only looked at the context %d times", n)
			}
			break
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("stopped at %d: %v", n, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
			t.Fatalf("stopped at %d: it has left %v, %v", n, files, err)
		}
	}
	db, err := goisam.Open(path, &goisam.Options{MustExist: true})
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}
