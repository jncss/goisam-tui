package main

import (
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jncss/ginput"
	"github.com/jncss/goisam"
)

type author struct {
	ID    int64     `goisam:"id,key,serial"`
	Name  string    `goisam:"name,unique:text"`
	Email *string   `goisam:"email"`
	Born  time.Time `goisam:"born"`
}

type book struct {
	ID     int64  `goisam:"id,key,serial"`
	Author int64  `goisam:"author,index,ref=authors"`
	Title  string `goisam:"title"`
}

type page struct {
	Book int64  `goisam:"book,key:1,ref=books:cascade"`
	Num  int64  `goisam:"num,key:2"`
	Text string `goisam:"text"`
}

type library struct {
	goisam.Tables[library]
	Authors *goisam.Store[author] `goisam:"authors"`
	Books   *goisam.Store[book]   `goisam:"books"`
	Pages   *goisam.Store[page]   `goisam:"pages"`
}

// openLibrary opens the database of the tests as another program would.
func openLibrary(t *testing.T, path string) (*goisam.DB, *library) {
	t.Helper()
	db, err := goisam.Open(path, &goisam.Options{Shared: true})
	if err != nil {
		t.Fatal(err)
	}
	l, err := goisam.OpenAll[library](db)
	if err != nil {
		t.Fatal(err)
	}
	return db, l
}

func newLibrary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.db")
	db, l := openLibrary(t, path)
	defer db.Close()
	err := l.Update(func(l *library) error {
		for _, name := range []string{"Rodoreda", "Pla", "Calders"} {
			a := author{Name: name, Born: time.Date(1908, 10, 10, 0, 0, 0, 0, time.UTC)}
			if err := l.Authors.Insert(&a); err != nil {
				return err
			}
			if name == "Calders" {
				continue
			}
			b := book{Author: a.ID, Title: "Title of " + name}
			if err := l.Books.Insert(&b); err != nil {
				return err
			}
			if err := l.Pages.Insert(&page{b.ID, 1, "one\ntwo\x1b[2J"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEditRecord(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	s := start(t, &app{}, path)
	s.see("authors", "books", "pages")
	s.press("enter")
	s.see("Rodoreda", "1908-10-10 00:00:00", "records: 3")
	s.press("e")
	s.see("goisam › library.db › authors", "Edit a record of authors", "Ctrl-S: save")
	s.press("ctrl-u", "pla", "ctrl-s")
	s.see("There is already a record in authors.name with pla", "Edit a record") // the form is still open
	s.press("ctrl-u", "Mercè", "tab", `""`, "ctrl-s")
	s.see("Record saved", "Mercè", `""`)
	s.press("a")
	s.see("Add a record to authors", "(the next number)")
	s.press("Capmany", "tab", "tab", "1918-02-30", "ctrl-s")
	s.see("The date must be like")
	s.press("ctrl-u", "1918-02-03 04:05", "ctrl-s")
	s.see("Record saved", "records: 4", "1918-02-03 04:05:00")
	s.press("c")
	s.see("Add a record to authors", "Capmany")
	s.press("esc")
	s.see("records: 4", "!Add a record")
	s.quit()

	db, l := openLibrary(t, path)
	defer db.Close()
	a, err := l.Authors.Get(1)
	if err != nil || a.Name != "Mercè" || a.Email == nil || *a.Email != "" || a.Born.Year() != 1908 {
		t.Errorf("author 1: %+v, %v", a, err)
	}
	a, err = l.Authors.Get(4)
	if err != nil || a.Name != "Capmany" || a.Email != nil || !a.Born.Equal(time.Date(1918, 2, 3, 4, 5, 0, 0, time.UTC)) {
		t.Errorf("author 4: %+v, %v", a, err)
	}
}

// Esc asks before it discards what has been written, but only if there is something.
func TestEscInForms(t *testing.T) {
	t.Parallel()
	const warning = "There are changes: press Esc again to discard them"
	s := start(t, &app{}, newLibrary(t))
	s.see("authors")
	s.press("enter", "e")
	s.see("Edit a record of authors")
	s.press("esc")
	s.see("records: 3", "!Edit a record", "!"+warning)
	s.press("e")
	s.see("Edit a record of authors")
	s.press("X", "esc")
	s.see(warning, "Edit a record of authors")
	s.press("Y")
	s.see("RodoredaXY", "!"+warning)
	s.press("esc")
	s.see(warning)
	s.press("esc")
	s.see("records: 3", "Rodoreda", "!RodoredaX", "!Edit a record")
	s.press("esc")
	s.see("authors", "books")
	s.press("d") // here what is written is only to confirm
	s.see("Type authors to confirm")
	s.press("auth", "esc")
	s.see("books", "!to confirm", "!"+warning)
	s.quit()
}

// A text with line breaks and escape sequences is shown without sending them to
// the terminal (see session.Write), and is only changed where it is edited.
func TestSpecialText(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	s := start(t, &app{}, path)
	s.see("pages")
	s.press("end", "enter")
	s.see(`one\ntwo\x1b[2J`)
	s.press("enter")
	s.see("  one\n", `two\x1b[2J`)
	s.press("e")
	s.see(`one\ntwo\x1b[2J`, "is a new line")
	s.press(`\n3`, "ctrl-s")
	s.see("Record saved", `two\x1b[2J`, "3\n")
	s.quit()
	db, l := openLibrary(t, path)
	defer db.Close()
	if p, err := l.Pages.Get(1, 1); err != nil || p.Text != "one\ntwo\x1b[2J\n3" {
		t.Errorf("text %q, %v", p.Text, err)
	}
}

func TestDeleteRecord(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	s := start(t, &app{}, path)
	s.see("authors")
	s.press("enter", "d")
	s.see("Delete the record 1? (y/N)")
	s.press("n")
	s.see("!Delete the record", "records: 3")
	s.press("d", "y")
	s.see("It is in use: books.author refers to 1", "records: 3")
	s.press("end", "d", "y")
	s.see("Record deleted", "records: 2", "!Calders")
	s.press("esc")
	s.see("Table")
	s.press("down", "enter", "d")
	s.see("Delete the record 1, and those of other tables that belong to it?")
	s.press("y")
	s.see("Record deleted", "records: 1")
	s.quit()
	db, l := openLibrary(t, path)
	defer db.Close()
	if _, err := l.Pages.Get(1, 1); !errors.Is(err, goisam.ErrNotFound) {
		t.Errorf("page of the deleted book: %v", err)
	}
}

func TestReferences(t *testing.T) {
	t.Parallel()
	s := start(t, &app{}, newLibrary(t))
	s.see("books")
	s.press("down", "enter", "down", "enter")
	s.see("Title of Pla", "→ authors")
	s.press("down", "enter")
	s.see("Pla", "authors 2")
	s.press("g")
	s.see("Title of Pla", "author = 2", "records: 1")
	s.press("esc", "esc", "left")
	s.see("Title of Rodoreda")
	s.press("esc", "home", "enter", "right")
	s.see("Title of Pla")
	s.quit()
}

func TestFilterAndOrder(t *testing.T) {
	t.Parallel()
	s := start(t, &app{}, newLibrary(t))
	s.see("authors")
	s.press("enter", "right", "f")
	s.see("Filter the records of authors", "contains")
	s.press(" ")
	s.see("> name", "email")
	s.press("esc") // only closes the list
	s.see("Filter the records of authors", "!email")
	s.press("esc")
	s.see("records: 3", "Rodoreda", "!Filter")
	s.press("f")
	s.see("Filter the records of authors", "contains")
	s.press("enter", "enter", "enter")
	s.see("Write what to look for")
	s.press("LÀ", "enter")
	s.see("!Rodoreda", "Pla", "records: 1", "name contains LÀ")
	s.press("F")
	s.see("Rodoreda", "!contains")
	s.press("o")
	s.see("primary key", "name text")
	s.press("down", "enter")
	s.see("order: name")
	if scr := s.screen(); strings.Index(scr, "Calders") > strings.Index(scr, "Pla") {
		t.Errorf("not in the order of the name:\n%s", scr)
	}
	s.press("right", "right", "t")
	s.see("-1932163200000000")
	s.press("t")
	s.see("1908-10-10")
	s.quit()
}

// What another program has changed meanwhile is not overwritten.
func TestChangedByAnother(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	s := start(t, &app{}, path)
	s.see("authors")
	s.press("enter", "e")
	s.see("Edit a record")
	db, l := openLibrary(t, path)
	defer db.Close()
	if err := l.Authors.Update(&author{ID: 1, Name: "Other"}); err != nil {
		t.Fatal(err)
	}
	s.press("X", "ctrl-s")
	s.see("Another program has changed this record")
	s.press("ctrl-c")
	s.see("!Edit a record", "Rodoreda")
	s.press("d", "y")
	s.see("Another program has changed this record")
	s.press("f5")
	s.see("Other")
	s.press("e", "!", "ctrl-s")
	s.see("Other!", "Record saved")
	s.quit()
}

func TestTables(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "new.db")
	s := start(t, &app{}, "")
	s.see("Open a file", "New file", versionLine())
	s.press("down", "enter")
	s.see("New file", "File:")
	s.press(path, "enter")
	s.see("There are no tables.", "new.db")
	s.press("a")
	s.see("Name of the table")
	s.press("things", "enter", "enter", "enter")
	s.see("Table made: things", "numbered by itself")
	s.press("a")
	s.see("Add a field to things")
	s.press("size", "enter", "home", "enter", "enter", "x", "enter")
	s.see("It is not a valid int64")
	s.press("ctrl-u", "7", "enter")
	s.see("Field added: size")
	s.press("l")
	s.see("Reference of the field size")
	s.press(" ", "down", "enter", "enter", "enter")
	s.see("First add an index that begins with this field")
	s.press("esc")
	s.see("There are changes: press Esc again to discard them")
	s.press("esc", "i")
	s.see("Add an index", "Fields: size")
	s.press(" desc", "enter", "enter", "enter")
	s.see("Index added: size", "size desc")
	s.press("n")
	s.see("Rename size")
	s.press("ctrl-u", "by_size", "enter")
	s.see("Now it is called by_size")
	s.press("d", "y")
	s.see("Index deleted: by_size", "!size desc")
	s.press("esc")
	s.see("things")
	s.press("n")
	s.see("Rename the table things")
	s.press("2", "enter")
	s.see("The table is now called things2")
	s.press("enter", "a")
	s.see("Add a record")
	s.press("5", "ctrl-s")
	s.see("Record saved", "records: 1")
	s.press("esc", "x")
	s.see("Delete the 1 records of things2")
	s.press("things", "enter")
	s.see("It is not the same name")
	s.press("2", "enter")
	s.see("The table things2 is empty")
	s.press("d")
	s.see("Delete the table things2")
	s.press("things2", "enter")
	s.see("Table deleted: things2", "There are no tables.")
	// Going back closes the file.
	s.press("esc")
	s.see("Open a file", "!new.db")
	db, err := goisam.Open(path, nil)
	if err != nil {
		t.Fatalf("after going back: %v", err)
	}
	db.Close()
	s.press("esc")
	s.ended()
}

func TestFileOperations(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	dir := filepath.Dir(path)
	s := start(t, &app{}, path)
	s.see("authors")
	s.press("m")
	s.see("Backup", "Load", "Convert an old file")
	_, lib := versions()
	s.press("enter")
	s.see("Information", "Format:", "goisam:        "+lib)
	s.press("esc", "?")
	s.see("Help", versionLine())
	s.press("esc")
	s.see("Convert an old file")
	s.press("down", "enter")
	s.see("The file is correct")
	s.press("down", "enter")
	s.see("Folder:")
	s.press("enter", "enter")
	s.see("Backup made: library-")
	s.press("down", "enter")
	s.see("New file:")
	s.press("library.db", "enter")
	s.see("The file already exists")
	s.press("ctrl-u", "small.db", "enter")
	s.see("Compacted and checked")
	s.press("down", "enter")
	s.see("Dump", "Table:")
	s.press("enter", "all.json", "enter")
	s.see("Dumped to all.json")
	s.press("down", "enter")
	s.see("Load", "Dump:")
	s.press("all.json", "enter")
	s.see("There is already a record in authors")
	backups, _ := filepath.Glob(filepath.Join(dir, "library-*.db.gz"))
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	s.press("down", "enter")
	s.see("Convert an old file", "File:")
	s.press("library.db", "enter") // the one that is open
	s.see("This file already has the current version")
	s.press("ctrl-u", "small.db", "enter")
	s.see("This file already has the current version")
	s.press("ctrl-c", "down", "enter")
	s.see("Backup:")
	s.press(filepath.Base(backups[0]), "enter", "restored.db", "enter")
	s.see("Backup restored and open", "restored.db", "authors")
	s.quit()

	for _, name := range []string{"small.db", "restored.db"} {
		db, l := openLibrary(t, filepath.Join(dir, name))
		if b, err := l.Books.Get(2); err != nil || b.Title != "Title of Pla" {
			t.Errorf("%s: %+v, %v", name, b, err)
		}
		db.Close()
	}
	f, err := os.Open(filepath.Join(dir, "all.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if st, err := goisam.Load(filepath.Join(dir, "loaded.db"), f); err != nil || st.Tables != 3 || st.Records != 7 {
		t.Errorf("load of the dump: %+v, %v", st, err)
	}
}

// oldFile makes a file with the previous version of the format, made by goisam 0.9
// (see testdata/format.go in goisam). With another version, it says that it is of it.
func oldFile(t *testing.T, version uint32) string {
	t.Helper()
	f, err := os.Open("testdata/v0.9.0.goisam.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	for _, at := range []uint32{0, le.Uint32(data[12:])} { // the two meta pages
		meta := data[at:]
		le.PutUint32(meta[8:], version)
		le.PutUint32(meta[72:], crc32.Checksum(meta[:72], crc32.MakeTable(crc32.Castagnoli)))
	}
	path := filepath.Join(t.TempDir(), "old.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func dumpOf(t *testing.T, path string) string {
	t.Helper()
	db, err := goisam.Open(path, &goisam.Options{MustExist: true, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var b strings.Builder
	if err := db.Dump(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// A file of the previous version is converted when it is opened, or from the menu.
func TestConvert(t *testing.T) {
	t.Parallel()
	path := oldFile(t, 3)
	dir := filepath.Dir(path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := start(t, &app{}, path)
	s.see("Convert old.db to the current version", "New file: old-new.db")
	s.press("esc")
	s.see("Open a file", "!old-new.db")
	s.press("down", "down", "enter")
	s.see("Convert an old file", "File:")
	s.press(path, "enter")
	s.see("Convert old.db to the current version", "New file: old-new.db")
	s.press("enter")
	s.see("Converted, checked and open", "old-new.db", "cities", "people")
	s.press("m", "end", "up", "enter") // and with a file open
	s.see("Open a file", "File:")
	s.press("old.db", "enter")
	s.see("Convert old.db to the current version", "New file: old-new2.db")
	s.press("enter")
	s.see("Converted, checked and open", "old-new2.db")
	s.quit()
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("the old file has changed (%v)", err)
	}
	want := filepath.Join(dir, "upgraded.db")
	if err := goisam.Upgrade(path, want); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"old-new.db", "old-new2.db"} {
		if got := dumpOf(t, filepath.Join(dir, name)); got != dumpOf(t, want) || !strings.Contains(got, "Girona") {
			t.Errorf("%s has not the same data", name)
		}
	}
}

func TestOtherVersions(t *testing.T) {
	t.Parallel()
	for version, want := range map[uint32]string{
		2: "The file is too old to be converted",
		3: "The file has the previous version of the format: convert it first",
		9: "The file is of a newer version of goisam",
	} {
		_, err := goisam.Open(oldFile(t, version), &goisam.Options{MustExist: true})
		if got := explain(err); !strings.HasPrefix(got, want) {
			t.Errorf("version %d: %q, want %q", version, got, want)
		}
		if isOld(err) != (version == 3) {
			t.Errorf("version %d: isOld is %v", version, isOld(err))
		}
	}
}

// Without any file open, a dump is made of another file and loaded into a new one.
func TestDumpAndLoad(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	dir := filepath.Dir(path)
	text, loaded := filepath.Join(dir, "all.json"), filepath.Join(dir, "loaded.db")
	s := start(t, &app{}, "")
	s.see("Load a dump")
	s.press("down", "down", "down", "enter")
	s.see("Dump", "Database:")
	s.press(path, "enter", text, "enter")
	s.see("Dumped to all.json", "Open a file")
	s.press("down", "enter")
	s.see("Load a dump", "Dump:")
	s.press(path, "enter", loaded, "enter") // it is not a dump
	s.see("Loading", "line 1", "invalid JSON")
	if left, _ := filepath.Glob(loaded + "*"); len(left) > 0 {
		t.Errorf("files left: %v", left)
	}
	s.press("esc", "enter")
	s.see("Load a dump", "Dump:")
	s.press(text, "enter", loaded, "enter")
	s.see("Loaded: 3 tables and 7 records", "loaded.db", "authors")
	s.press("m", "down", "down", "down", "down", "enter")
	s.see("Dump", "Table:")
	s.press("right", "enter", "one.json", "enter") // only the first table
	s.see("Dumped to one.json")
	s.press("end", "enter")
	s.see("New file", "File:")
	s.press("other.db", "enter")
	s.see("other.db", "There are no tables")
	s.press("m", "down", "down", "down", "down", "down", "enter")
	s.see("Load", "Dump:")
	s.press("one.json", "enter")
	s.see("Loaded: 1 tables and 3 records")
	s.press("esc")
	s.see("authors", "!books")
	s.quit()
	if dumpOf(t, loaded) != dumpOf(t, path) {
		t.Error("what is loaded is not the same")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f, err := os.Open(text)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	stopped := filepath.Join(dir, "stopped.db")
	if _, err := goisam.Load(stopped, ctxReader{ctx, f}); explain(err) != "Stopped" {
		t.Errorf("stopped: %v", err)
	}
	if left, _ := filepath.Glob(stopped + "*"); len(left) > 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestReadOnly(t *testing.T) {
	t.Parallel()
	path := newLibrary(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := start(t, &app{readOnly: true}, path)
	s.see("read-only", "!rename")
	for _, k := range []string{"a", "n", "x", "d"} {
		s.press(k)
		s.see("The file is open only for reading")
	}
	s.press("enter")
	s.see("Rodoreda")
	for _, k := range []string{"a", "e", "c", "d"} {
		s.press(k)
		s.see("The file is open only for reading")
	}
	s.press("enter", "e")
	s.see("The file is open only for reading", "Rodoreda")
	s.press("esc", "s", "a")
	s.see("The file is open only for reading")
	s.quit()
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("the file has changed (%v)", err)
	}
}

func TestOpenErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := start(t, &app{}, filepath.Join(dir, "missing.db"))
	s.see("The file does not exist", "Open a file")
	if _, err := os.Stat(filepath.Join(dir, "missing.db")); err == nil {
		t.Error("the file was made")
	}
	path := filepath.Join(dir, "locked.db")
	db, err := goisam.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s.press("enter")
	s.see("File:")
	s.press(path, "enter")
	s.see("Another program has the file open, and not in shared mode")
	s.quit()
}

// The screen follows the size of the terminal, also when it is tiny.
func TestResize(t *testing.T) {
	t.Parallel()
	s := start(t, &app{}, newLibrary(t))
	s.see("authors")
	s.press("enter")
	s.see("Calders")
	s.resize(100, 7) // two records
	s.see("Rodoreda", "Pla", "!Calders")
	s.press("down", "down")
	s.see("!Rodoreda", "Calders")
	for _, size := range [][2]int{{10, 3}, {1, 1}, {3, 2}, {20, 5}} {
		s.resize(size[0], size[1])
		time.Sleep(resizePoll + 50*time.Millisecond)
		s.press("up", "down", "enter", "esc", "?", "esc")
	}
	s.resize(100, 24)
	s.see("Rodoreda", "Pla", "Calders", "records: 3")
	s.quit()
}

// A long operation says what it does and can be stopped.
func TestBusy(t *testing.T) {
	t.Parallel()
	a := &app{screens: []screen{&welcomeScreen{}}}
	s := startFunc(t, a, func() error {
		err := a.busy("Working…", true, func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		if !errors.Is(err, context.Canceled) {
			return errors.New("not cancelled")
		}
		return nil
	})
	s.see("Working…  (Esc to stop)")
	s.press("x", "down", "esc")
	s.ended()
}

// The operations with the whole file can be stopped, and then they leave nothing.
func TestStopFileOperations(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		what string
		keys []string // from the file menu
	}{
		{"Checking…", []string{"down", "enter"}},
		{"Making the backup…", []string{"down", "down", "enter", "enter", "enter"}},
		{"Compacting…", []string{"down", "down", "down", "enter", "made.db", "enter"}},
		{"Converting…", []string{"end", "up", "up", "up", "enter", "old.db", "enter", "ctrl-u", "made.db", "enter"}},
		{"Restoring…", []string{"end", "up", "up", "enter", "copy.db", "enter", "made.db", "enter"}},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			path := newLibrary(t)
			dir := filepath.Dir(path)
			if err := os.Rename(oldFile(t, 3), filepath.Join(dir, "old.db")); err != nil {
				t.Fatal(err)
			}
			db, _ := openLibrary(t, path)
			if err := errors.Join(db.CopyTo(filepath.Join(dir, "copy.db")), db.Close()); err != nil {
				t.Fatal(err)
			}
			// The operation begins when it is already stopped; the other ones are quick.
			a := &app{busyDelay: 500 * time.Millisecond, busyStart: func(ctx context.Context, what string) {
				if what == c.what {
					<-ctx.Done()
				}
			}}
			s := startFunc(t, a, func() error { return a.run(path) })
			s.see("authors")
			s.press("m")
			s.see("Compact")
			s.press(c.keys...)
			s.see(c.what + "  (Esc to stop)")
			s.press("esc")
			s.see("✗ Stopped", "Compact") // the menu is still there
			s.quit()
			files, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				if n := f.Name(); n != "library.db" && n != "library.db-readers" && n != "old.db" && n != "copy.db" {
					t.Errorf("it has left %s", n)
				}
			}
		})
	}
}

// A field can be marked as a date, which stays in the file.
func TestMarkDate(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "things.db")
	def := goisam.Def{Name: "things", Key: []goisam.KeyField{{Name: "id"}}, Fields: []goisam.Field{
		{Name: "id", Kind: goisam.Int64, Serial: true}, {Name: "at", Kind: goisam.Int64}, {Name: "text", Kind: goisam.String}}}
	open := func(create bool) (marked bool) {
		t.Helper()
		db, err := goisam.Open(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		err = db.Update(func(tx *goisam.Tx) error {
			if create {
				table, err := tx.CreateTable(def)
				if err != nil {
					return err
				}
				return table.Insert(nil, int64(7_000_000), "x")
			}
			table, err := tx.Table("things")
			if err != nil {
				return err
			}
			d, err := table.Def()
			marked = err == nil && d.Fields[1].Time
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return marked
	}
	open(true)
	s := start(t, &app{}, path)
	s.see("things")
	s.press("enter")
	s.see("7000000")
	s.press("esc", "s")
	s.see("numbered by itself")
	s.press("t")
	s.see("A field that is numbered by itself cannot be a date")
	s.press("end", "t")
	s.see("Only the int64 fields can be dates")
	s.press("up", "t")
	s.see("Marked as a date: at")
	s.press("esc", "enter")
	s.see("1970-01-01 00:00:07", "!7000000")
	s.quit()
	if !open(false) {
		t.Error("the file does not have the mark")
	}
	s = start(t, &app{}, path)
	s.see("things")
	s.press("s", "down", "t")
	s.see("No longer marked as a date: at")
	s.press("esc", "enter")
	s.see("7000000")
	s.quit()
	if open(false) {
		t.Error("the file still has the mark")
	}
}

// A form that is shown after a long operation must not lose the first key that is
// written in it. Where the system cannot tell whether there is a key without
// reading it, another one has to be pressed before.
func TestFormAfterBusy(t *testing.T) {
	t.Parallel()
	for name, asks := range map[string]bool{"ready": false, "not ready": true} {
		t.Run(name, func(t *testing.T) {
			a := &app{screens: []screen{&welcomeScreen{}}}
			finish := make(chan struct{})
			s := startFunc(t, a, func() error {
				if asks {
					a.t.ready = func(int, time.Duration) (bool, bool) { return false, false }
				}
				if err := a.busy("Working…", false, func(context.Context) error { <-finish; return nil }); err != nil {
					return err
				}
				v, err := a.form("The form", "", func(f *ginput.Form) { f.Add("x", ginput.New(10).WithPrompt("Text: ")) })
				if err == nil && v["x"] != "abc" {
					err = errors.New("written " + v["x"])
				}
				return err
			})
			s.see("Working…")
			s.press("z") // it is not for the form
			close(finish)
			if asks {
				s.see("Press a key to go on")
				s.press(" ")
			}
			s.see("The form", "Text:")
			s.press("a", "b", "c", "enter")
			s.ended()
		})
	}
}
