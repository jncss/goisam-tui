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
		{label: tr("Restore a backup"), do: askRestore},
		{label: tr("Quit"), do: func(*app) error { return errQuit }},
	}
}

func (s *welcomeScreen) draw(a *app, c *canvas, top, height int) {
	c.put(top+1, 2, bold, tr("Manager of goisam databases"))
	drawMenu(a, c, &s.list, top+2, height-2, s.items())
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
		{label: tr("Export"), detail: tr("write the tables as JSON"), do: askExport},
		{label: tr("Import"), detail: tr("load what has been exported"), writes: true, do: askImport},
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
	err = a.busy(tr("Restoring…"), false, func(context.Context) error { return goisam.Restore(v["backup"], v["file"]) })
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
	return a.push(&textScreen{name: tr("Information"), lines: []string{
		tr("File:          %s", clean(a.path)),
		tr("Size:          %s", size),
		tr("Free inside:   %s", byteSize(free)),
		tr("Pages:         %d of %d bytes", st.NumPages, st.PageSize),
		tr("Format:        version %d", st.Format),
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
	if err := a.busy(tr("Checking…"), false, func(context.Context) error { return a.db.Check() }); err != nil {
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
	err = a.busy(tr("Making the backup…"), false, func(context.Context) (err error) {
		path, err = a.db.Backup(v["dir"], &goisam.BackupOptions{Keep: keep})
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
	err = a.busy(tr("Compacting…"), false, func(context.Context) error {
		if err := a.db.CopyTo(v["file"]); err != nil {
			return err
		}
		// If the original had something wrong, so does the copy.
		db, err := goisam.Open(v["file"], &goisam.Options{ReadOnly: true})
		if err != nil {
			return err
		}
		defer db.Close()
		before, after = a.db.Stats(), db.Stats()
		return db.Check()
	})
	if err != nil {
		return err
	}
	size := func(s goisam.Stats) string { return byteSize(int64(s.NumPages) * int64(s.PageSize)) }
	a.say("Compacted and checked: from %s to %s", size(before), size(after))
	return nil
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

func askExport(a *app) error {
	var names []string
	err := a.view(func(tx *goisam.Tx) (err error) {
		names, err = tx.Tables()
		return err
	})
	if err != nil {
		return err
	}
	v, err := a.form(tr("Export"), fileHelp(), func(f *ginput.Form) {
		table := ginput.NewSelect().WithPrompt(tr("Table:    ")).WithOption("", tr("all")).WithList(0)
		for _, n := range names {
			table.WithOption(n, clean(n))
		}
		f.AddSelect("table", table)
		f.AddFile("file", a.fileField(tr("New file: ")).WithNew()).WithRules("file", ginput.Required(), newFile())
	})
	if err != nil {
		return err
	}
	if v["table"] != "" {
		names = []string{v["table"]}
	}
	err = a.busy(tr("Exporting…"), true, func(ctx context.Context) error { return export(ctx, a.db, v["file"], names) })
	if err != nil {
		return err
	}
	a.say("Exported to %s", clean(filepath.Base(v["file"])))
	return nil
}

// export writes some tables to a new file. If it cannot finish, it leaves none.
func export(ctx context.Context, db *goisam.DB, path string, names []string) error {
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

func askImport(a *app) error {
	title := tr("Import") + "\n" + tr("The records are added to those of the tables, which are made if they do not exist.")
	v, err := a.form(title, fileHelp(), func(f *ginput.Form) {
		f.AddFile("file", a.fileField(tr("File: "))).WithRules("file", ginput.Required())
	})
	if err != nil {
		return err
	}
	var st goisam.LoadStats
	err = a.busy(tr("Importing…"), true, func(ctx context.Context) error {
		f, err := os.Open(v["file"])
		if err != nil {
			return err
		}
		defer f.Close()
		st, err = a.db.Load(ctxReader{ctx, f})
		return err
	})
	if err != nil {
		return err
	}
	a.times = map[string][]bool{}
	a.say("Imported: %d tables and %d records", st.Tables, st.Records)
	return nil
}
