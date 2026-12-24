package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jncss/ginput"
	"github.com/jncss/goisam"
)

// welcomeScreen is the first one, without any file open.
type welcomeScreen struct{ list list }

func (s *welcomeScreen) title() string { return "" }

func (s *welcomeScreen) hints() []hint { return (&menuScreen{}).hints() }

func (s *welcomeScreen) load(context.Context, *app) error { return nil }

func (s *welcomeScreen) items() []menuItem {
	return []menuItem{
		{label: tr("Open a file"), do: askOpen},
		{label: tr("New file"), do: askNew},
		{label: tr("Convert an old file"), detail: tr("to the current version of the format"), do: askConvert},
		{label: tr("Dump"), detail: tr("write the tables of a file as JSON"), do: askDump},
		{label: tr("Load a dump"), detail: tr("in a new file"), do: askLoadNew},
		{label: tr("Restore a backup"), do: askRestore},
		{label: tr("Quit"), do: func(*app) error { return errQuit }},
	}
}

func (s *welcomeScreen) draw(a *app, c *canvas, top, height int) {
	drawMenu(a, c, &s.list, top, height, tr("Manager of goisam databases"), s.items())
	if row := len(s.items()) + 4; row < height { // below the frame
		c.put(top+row, 3, faint, versionLine())
	}
}

func (s *welcomeScreen) key(a *app, k string) error {
	items := s.items()
	if s.list.key(k, len(items), len(items)) || k != "enter" {
		return nil
	}
	return chooseItem(a, items[s.list.sel], true)
}

// fileMenu has what can be done with the whole file.
func fileMenu(a *app) *menuScreen {
	return &menuScreen{name: tr("File"), stay: true, items: []menuItem{
		{label: tr("Information"), detail: tr("size, pages and format"), do: showInfo},
		{label: tr("Check"), detail: tr("read all of it, to see that it is correct"), do: checkFile},
		{label: tr("Backup"), detail: tr("compressed and checked, in a folder"), do: askBackup},
		{label: tr("Compact"), detail: tr("copy it to a new file, without free space"), do: askCompact},
		{label: tr("Dump"), detail: tr("write the tables as JSON"), do: askDump},
		{label: tr("Load"), detail: tr("add to this file what a dump has"), writes: true, do: askLoad},
		{label: tr("Convert an old file"), detail: tr("to the current version of the format"), do: askConvert},
		{label: tr("Restore a backup"), detail: tr("in a new file"), do: askRestore},
		{label: tr("Open a file"), detail: tr("and close this one"), do: askOpen},
		{label: tr("New file"), detail: tr("and close this one"), do: askNew},
	}}
}

// dir is where the file lists start.
func (a *app) dir() string {
	if a.path != "" {
		return filepath.Dir(a.path)
	}
	return "."
}

func (a *app) fileField(prompt string) *ginput.FileInput {
	return ginput.NewFile().WithDir(a.dir()).WithPrompt(prompt).WithWidth(60)
}

func fileHelp() string { return tr("Ctrl-O or Space: list of files") }

// newFile is a rule for the files that are going to be made.
func newFile() ginput.Rule {
	return ginput.Check(func(path string) error {
		if _, err := os.Lstat(path); err == nil {
			return errors.New(tr("The file already exists"))
		}
		return nil
	})
}

func askOpen(a *app) error {
	v, err := a.form(tr("Open a file"), fileHelp(), func(f *ginput.Form) {
		f.AddFile("file", a.fileField(tr("File: "))).WithRules("file", ginput.Required())
	})
	if err != nil {
		return err
	}
	return a.openFile(v["file"], false)
}

func askNew(a *app) error {
	v, err := a.form(tr("New file"), fileHelp(), func(f *ginput.Form) {
		f.AddFile("file", a.fileField(tr("File: ")).WithNew()).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	if a.readOnly {
		return errReadOnly()
	}
	return a.openFile(v["file"], true)
}

func askRestore(a *app) error {
	v, err := a.form(tr("Restore a backup"), fileHelp(), func(f *ginput.Form) {
		f.AddFile("backup", a.fileField(tr("Backup:   "))).WithRules("backup", ginput.Required())
		f.AddFile("file", a.fileField(tr("New file: ")).WithNew()).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	err = a.busy(tr("Restoring…"), true, func(ctx context.Context) error { return goisam.RestoreContext(ctx, v["backup"], v["file"]) })
	if err != nil {
		return err
	}
	if err := a.openFile(v["file"], false); err != nil {
		return err
	}
	a.say("Backup restored and open")
	return nil
}

func showInfo(a *app) error {
	st := a.db.Stats()
	size := "?"
	if fi, err := os.Stat(a.path); err == nil {
		size = byteSize(fi.Size())
	}
	free := int64(st.FreePages+st.PendingPages) * int64(st.PageSize)
	mine, lib := versions()
	heads := textWidth(tr("File:          %s", ""))
	return a.push(&textScreen{name: tr("Information"), heads: heads, headSt: label, lines: []string{
		tr("File:          %s", clean(a.path)),
		tr("Size:          %s", size),
		tr("Free inside:   %s", byteSize(free)),
		tr("Pages:         %d of %d bytes", st.NumPages, st.PageSize),
		tr("Format:        version %d", st.Format),
		"",
		pad("goisam-tui:", heads, false) + mine,
		pad("goisam:", heads, false) + lib,
	}})
}

func byteSize(n int64) string {
	if n < 1024 {
		return fmt.Sprint(n, " B")
	}
	f := float64(n)
	for _, unit := range []string{"KB", "MB", "GB"} {
		if f /= 1024; f < 1024 {
			return fmt.Sprintf("%.1f %s", f, unit)
		}
	}
	return fmt.Sprintf("%.1f TB", f/1024)
}

func checkFile(a *app) error {
	if err := a.busy(tr("Checking…"), true, a.db.CheckContext); err != nil {
		return err
	}
	a.say("The file is correct")
	return nil
}

func askBackup(a *app) error {
	v, err := a.form(tr("Backup"), fileHelp(), func(f *ginput.Form) {
		f.AddFile("dir", ginput.NewFolder().WithDir(a.dir()).WithDefault(a.dir()).WithPrompt(tr("Folder: ")).WithWidth(60)).
			WithRules("dir", ginput.Required())
		f.Add("keep", ginput.New(4).WithValidator(ginput.ValidDigits).WithPrompt(tr("Copies to keep: ")))
		f.OnEnter("keep", func(string, map[string]string) {
			f.SetStatus(tr("empty: all of them. With a number, the oldest copies of this file in the folder are deleted"), 0)
		})
		f.OnExit("keep", func(string, map[string]string) { f.ClearStatus() })
	})
	if err != nil {
		return err
	}
	keep, _ := strconv.Atoi(v["keep"]) // only digits; empty is 0, all
	var path string
	err = a.busy(tr("Making the backup…"), true, func(ctx context.Context) (err error) {
		path, err = a.db.BackupContext(ctx, v["dir"], &goisam.BackupOptions{Keep: keep})
		return err
	})
	if err != nil && path != "" {
		return errors.New(tr("The backup %s is made, but the old ones could not be deleted: %s", clean(path), explain(err)))
	}
	if err != nil {
		return err
	}
	a.say("Backup made: %s", clean(filepath.Base(path)))
	return nil
}

func askCompact(a *app) error {
	v, err := a.form(tr("Compact")+"\n"+tr("This file is not touched."), fileHelp(), func(f *ginput.Form) {
		f.AddFile("file", a.fileField(tr("New file: ")).WithNew()).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	var before, after goisam.Stats
	err = a.busy(tr("Compacting…"), true, func(ctx context.Context) (err error) {
		before = a.db.Stats()
		after, err = compact(ctx, a.db, v["file"])
		return err
	})
	if err != nil {
		return err
	}
	size := func(s goisam.Stats) string { return byteSize(int64(s.NumPages) * int64(s.PageSize)) }
	a.say("Compacted and checked: from %s to %s", size(before), size(after))
	return nil
}

// compact copies a database to a new file, which it checks. If it is stopped, it
// leaves none.
func compact(ctx context.Context, db *goisam.DB, path string) (goisam.Stats, error) {
	if err := db.CopyToContext(ctx, path); err != nil {
		return goisam.Stats{}, err
	}
	// If the original had something wrong, so does the copy.
	made, err := goisam.Open(path, &goisam.Options{ReadOnly: true})
	if err != nil {
		return goisam.Stats{}, err
	}
	st := made.Stats()
	err = made.CheckContext(ctx)
	made.Close()
	if err != nil && ctx.Err() != nil { // it is not known whether it is correct
		os.Remove(path)
	}
	return st, err
}

// The readers and writers with a context stop when it does.
type ctxWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w ctxWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(b)
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (r ctxReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

// askDump writes tables of the open file as JSON or, if there is none open, all
// those of another one.
func askDump(a *app) error {
	var names []string
	if a.db != nil {
		err := a.view(func(tx *goisam.Tx) (err error) {
			names, err = tx.Tables()
			return err
		})
		if err != nil {
			return err
		}
	}
	v, err := a.form(tr("Dump"), fileHelp(), func(f *ginput.Form) {
		if a.db != nil {
			table := ginput.NewSelect().WithPrompt(tr("Table:    ")).WithOption("", tr("all")).WithList(0)
			for _, n := range names {
				table.WithOption(n, clean(n))
			}
			f.AddSelect("table", table)
		} else {
			f.AddFile("db", a.fileField(tr("Database: "))).WithRules("db", ginput.Required())
		}
		f.AddFile("file", a.fileField(tr("New file: ")).WithNew()).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	if v["table"] != "" {
		names = []string{v["table"]}
	}
	db := a.db
	if db == nil {
		if db, _, err = a.openDB(v["db"], false, true); err != nil {
			return err
		}
		defer db.Close()
	}
	err = a.busy(tr("Dumping…"), true, func(ctx context.Context) error { return dump(ctx, db, v["file"], names) })
	if err != nil {
		return err
	}
	a.say("Dumped to %s", clean(filepath.Base(v["file"])))
	return nil
}

// dump writes some tables to a new file, or all of them if there are no names. If
// it cannot finish, it leaves none.
func dump(ctx context.Context, db *goisam.DB, path string, names []string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(ctxWriter{ctx, f})
	err = db.Dump(w, names...)
	err = errors.Join(err, w.Flush(), f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}

// askLoad loads a dump into the open file.
func askLoad(a *app) error {
	title := tr("Load") + "\n" + tr("The records are added to those of the tables, which are made if they do not exist.")
	v, err := a.form(title, fileHelp(), func(f *ginput.Form) {
		f.AddFile("dump", a.fileField(tr("Dump: "))).WithRules("dump", ginput.Required())
	})
	if err != nil {
		return err
	}
	st, err := a.load(v["dump"], a.db.Load)
	if err != nil {
		return err
	}
	a.times = map[string][]bool{}
	a.sayLoaded(st)
	return nil
}

// askLoadNew makes a file with what there is in a dump, and opens it.
func askLoadNew(a *app) error {
	v, err := a.form(tr("Load a dump"), fileHelp(), func(f *ginput.Form) {
		f.AddFile("dump", a.fileField(tr("Dump:     "))).WithRules("dump", ginput.Required())
		f.AddFile("file", a.fileField(tr("New file: ")).WithNew()).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	st, err := a.load(v["dump"], func(r io.Reader) (goisam.LoadStats, error) { return goisam.Load(v["file"], r) })
	if err != nil {
		return err
	}
	if err := a.openFile(v["file"], false); err != nil {
		return err
	}
	a.sayLoaded(st)
	return nil
}

// load gives a dump to f. If it is stopped, f gets an error and loads nothing.
func (a *app) load(path string, f func(io.Reader) (goisam.LoadStats, error)) (st goisam.LoadStats, err error) {
	err = a.busy(tr("Loading…"), true, func(ctx context.Context) error {
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		st, err = f(ctxReader{ctx, in})
		return err
	})
	return st, err
}

func (a *app) sayLoaded(st goisam.LoadStats) {
	a.say("Loaded: %d tables and %d records", st.Tables, st.Records)
}

// askConvert asks for a file with the previous version of the format.
func askConvert(a *app) error {
	v, err := a.form(tr("Convert an old file"), fileHelp(), func(f *ginput.Form) {
		f.AddFile("file", a.fileField(tr("File: "))).WithRules("file", ginput.Required())
		f.OnSubmit(func(v map[string]string) error { return keepOpen("file", a.checkOld(v["file"])) })
	})
	if err != nil {
		return err
	}
	return a.convert(v["file"])
}

// checkOld returns an error if a file does not have to be converted, or cannot be.
func (a *app) checkOld(path string) error {
	var err error
	if !a.isOpen(path) {
		var db *goisam.DB
		if db, err = goisam.Open(path, &goisam.Options{MustExist: true, ReadOnly: true}); isOld(err) {
			return nil
		}
		if err == nil {
			err = db.Close()
		}
	}
	if err == nil {
		err = errors.New(tr("This file already has the current version of the format"))
	}
	return err
}

// convert makes a new file from one with the previous version of the format, and
// opens it.
func (a *app) convert(from string) error {
	from, err := filepath.Abs(from)
	if err != nil {
		return err
	}
	title := tr("Convert %s to the current version", clean(filepath.Base(from))) + "\n" +
		tr("This file is not touched.") + " " + tr("Programs with an older goisam cannot open the new one.")
	v, err := a.form(title, fileHelp(), func(f *ginput.Form) {
		file := a.fileField(tr("New file: ")).WithNew().WithDir(filepath.Dir(from)).WithDefault(filepath.Base(nameFor(from)))
		f.AddFile("file", file).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	// Upgrade checks the new file before giving it its name.
	err = a.busy(tr("Converting…"), true, func(ctx context.Context) error { return goisam.UpgradeContext(ctx, from, v["file"]) })
	if err != nil {
		return err
	}
	if err := a.openFile(v["file"], false); err != nil {
		return err
	}
	a.say("Converted, checked and open")
	return nil
}

// nameFor suggests a name that is free for a file made from path.
func nameFor(path string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext) + "-new"
	for name, i := base+ext, 2; ; name, i = fmt.Sprint(base, i, ext), i+1 {
		if _, err := os.Lstat(name); err != nil {
			return name
		}
	}
}
