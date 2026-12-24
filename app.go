package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jncss/ginput"
	"github.com/jncss/goisam"
)

var (
	errCancel = errors.New("cancelled")
	errQuit   = errors.New("quit")
)

// busyDelay is how long an operation lasts before the screen tells it.
const busyDelay = 150 * time.Millisecond

// hint is a key that a screen uses. The help line shows those with a short text,
// and the help screen all of them.
type hint struct {
	key, short, long string
	writes           bool // it changes the database
}

// screen is one of the screens that the application shows, one over another.
type screen interface {
	title() string
	hints() []hint
	// load reads what the screen shows. It is called when the screen appears,
	// when it comes back, and after changing the size.
	load(ctx context.Context, a *app) error
	draw(a *app, c *canvas, top, height int)
	key(a *app, k string) error
}

type app struct {
	t        *terminal
	db       *goisam.DB
	path     string
	readOnly bool // asked for when starting
	fileRO   bool // the open file can only be read

	screens  []screen
	msg      string
	msgStyle style
	prev     *canvas // what the terminal shows; nil = unknown
	stale    bool    // the size changed while something else was going on

	times map[string][]bool // by table: which fields are shown as dates

	busyDelay time.Duration                          // if it is not 0, instead of the constant
	busyStart func(ctx context.Context, what string) // for the tests: called before each operation
}

func (a *app) canWrite() bool { return a.db != nil && !a.fileRO }

// bodyHeight is how many rows a screen has: all but the title, the messages and
// the keys.
func (a *app) bodyHeight() int { return max(1, a.t.h-3) }

func (a *app) top() screen { return a.screens[len(a.screens)-1] }

// run shows the application until the user quits. Unless it is empty, path is the
// file to open.
func (a *app) run(path string) error {
	a.screens = []screen{&welcomeScreen{}}
	defer func() {
		if a.db != nil {
			a.db.Close()
		}
	}()
	if path != "" {
		if err := a.openFile(path, false); err != nil {
			a.fail(err)
		}
	}
	for {
		if a.stale {
			a.stale = false
			a.reload()
		}
		a.draw()
		ev := a.t.wait(nil)
		if ev.err != nil {
			return ev.err
		}
		if ev.kind == evResize {
			a.reload()
			continue
		}
		a.msg = ""
		err := a.handle(ev.key)
		if errors.Is(err, errQuit) {
			return a.close()
		}
		if err != nil {
			a.fail(err)
		}
	}
}

func (a *app) handle(k string) error {
	s := a.top()
	for _, h := range s.hints() {
		if h.writes && h.key == k && !a.canWrite() {
			return errReadOnly()
		}
	}
	switch k {
	case "q":
		return errQuit
	case "esc":
		if len(a.screens) == 1 {
			return errQuit
		}
		return a.pop()
	case "?", "f1":
		if _, ok := s.(*textScreen); !ok {
			return a.push(helpScreen(s))
		}
	case "f5":
		return a.loadTop()
	}
	return s.key(a, k)
}

// push shows a screen over the current one, unless it cannot be loaded.
func (a *app) push(s screen) error {
	a.screens = append(a.screens, s)
	if err := a.loadTop(); err != nil {
		a.screens = a.screens[:len(a.screens)-1]
		return err
	}
	return nil
}

// pop goes back to the previous screen, which is loaded again because the data
// may have changed. Leaving the tables closes the file.
func (a *app) pop() error {
	if len(a.screens) == 2 { // only the first one, without a file, is left
		if err := a.close(); err != nil {
			return err
		}
	}
	a.screens = a.screens[:len(a.screens)-1]
	a.reload()
	return nil
}

// reload loads the current screen. If it cannot be, because what it showed is no
// longer there, it goes back.
func (a *app) reload() {
	for {
		err := a.loadTop()
		if err == nil {
			return
		}
		a.fail(err)
		if len(a.screens) == 1 || errors.Is(err, context.Canceled) {
			return
		}
		a.screens = a.screens[:len(a.screens)-1]
	}
}

func (a *app) loadTop() error {
	s := a.top()
	return a.busy(tr("Reading…"), true, func(ctx context.Context) error { return s.load(ctx, a) })
}

func (a *app) say(format string, args ...any) { a.msg, a.msgStyle = tr(format, args...), success }

// fail shows an error: in the message line, or in a screen if it is long.
func (a *app) fail(err error) {
	if errors.Is(err, errCancel) {
		return
	}
	a.msg, a.msgStyle = explain(err), failure
	if textWidth(a.msg) > a.t.w-4 {
		a.screens = append(a.screens, &textScreen{name: tr("Error"), lines: strings.Split(a.msg, "\n")})
		a.msg = ""
	}
}

func (a *app) draw() {
	c := newCanvas(a.t.w, a.t.h)
	a.drawTitle(c)
	s := a.top()
	if h := a.bodyHeight(); a.t.h > 3 {
		s.draw(a, c, 1, h)
	}
	a.drawMessage(c)
	a.drawHints(c, s.hints())
	c.flush(a.t.out, a.prev)
	a.prev = c
}

// drawMessage shows the message over the keys or, if there is none, a line.
func (a *app) drawMessage(c *canvas) {
	row := a.t.h - 2
	switch {
	case a.msg == "" && a.t.h > 3:
		c.put(row, 1, frame, strings.Repeat("─", max(0, c.w-2)))
	case a.msg != "":
		mark := map[style]string{success: "✓ ", failure: "✗ ", question: "● "}[a.msgStyle]
		c.put(row, 1, a.msgStyle, mark+a.msg)
	}
}

func (a *app) drawTitle(c *canvas) {
	c.fill(0, bar)
	parts := []string{"goisam"}
	if a.db != nil {
		parts = append(parts, clean(filepath.Base(a.path)))
	}
	for _, s := range a.screens {
		if t := s.title(); t != "" {
			parts = append(parts, t)
		}
	}
	right := ""
	if a.db != nil && a.fileRO {
		right = tr("read-only")
	}
	room := a.t.w - 2
	if right != "" {
		room -= textWidth(right) + 2
	}
	// The last parts are the ones that matter.
	text := strings.Join(parts, " › ")
	for len(parts) > 1 && textWidth(text) > room {
		parts = parts[1:]
		text = "… › " + strings.Join(parts, " › ")
	}
	text = shorten(text, room)
	c.put(0, 1, bar, text)
	here := text
	if i := strings.LastIndex(text, " › "); i >= 0 {
		here = text[i+len(" › "):]
	}
	c.restyle(0, 1+textWidth(text)-textWidth(here), 1+textWidth(text), barHere)
	if right != "" {
		c.put(0, a.t.w-1-textWidth(right), barNote, right)
	}
}

func (a *app) drawHints(c *canvas, hs []hint) {
	last := []hint{{key: "?", short: tr("help")}}
	if _, ok := a.top().(*textScreen); ok {
		last = []hint{{key: "esc", short: tr("back")}}
	}
	length := func(h hint) int { return textWidth(keyName(h.key)) + 1 + textWidth(h.short) + 2 }
	col, room := 1, a.t.w-1
	for _, h := range last {
		room -= length(h)
	}
	show := func(h hint) {
		col = c.put(a.t.h-1, col, keyCap, keyName(h.key))
		col = c.put(a.t.h-1, col, faint, " "+h.short) + 2
	}
	for _, h := range hs {
		if h.short == "" || h.writes && !a.canWrite() {
			continue
		}
		if col+length(h) > room {
			break
		}
		show(h)
	}
	for _, h := range last {
		show(h)
	}
}

// keyName returns how a key is shown to the user.
func keyName(k string) string {
	switch k {
	case "enter":
		return tr("Enter")
	case "esc":
		return "Esc"
	case "tab":
		return "Tab"
	case "left", "right", "up", "down":
		return map[string]string{"left": "←", "right": "→", "up": "↑", "down": "↓"}[k]
	}
	if len([]rune(k)) > 1 && k[0] == 'f' {
		return strings.ToUpper(k)
	}
	return k
}

// busy does something that can take long without leaving the screen frozen. If it
// can be stopped, Escape cancels ctx.
func (a *app) busy(what string, stoppable bool, f func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	var err error
	var panicked any
	go func() {
		defer close(done)
		defer func() { panicked = recover() }() // so that it happens with the terminal restored
		if a.busyStart != nil {
			a.busyStart(ctx, what)
		}
		err = f(ctx)
	}()
	delay := busyDelay
	if a.busyDelay > 0 {
		delay = a.busyDelay
	}
	select {
	case <-done:
	case <-time.After(delay):
		text := "● " + what
		if stoppable {
			text += "  " + tr("(Esc to stop)")
		}
		// The screen itself cannot be drawn: f may be changing it.
		c := newCanvas(a.t.w, a.t.h)
		if a.prev != nil && a.prev.w == c.w && a.prev.h == c.h {
			copy(c.lines, a.prev.lines)
		} else {
			a.drawTitle(c)
		}
		if row := c.h - 2; row >= 0 {
			c.lines[row] = make([]cell, c.w) // not that of a.prev
			c.fill(row, 0)
			c.put(row, 1, question, text)
		}
		c.flush(a.t.out, a.prev)
		a.prev = c
		for {
			ev := a.t.wait(done)
			if ev.kind == evDone || ev.err != nil {
				break
			}
			if ev.kind == evResize {
				a.prev, a.stale = nil, true
			} else if stoppable && ev.key == "esc" {
				cancel()
			}
		}
		<-done
	}
	if panicked != nil {
		panic(panicked)
	}
	return err
}

// ask shows a question in the message line and waits for yes or no.
func (a *app) ask(format string, args ...any) error {
	a.msg, a.msgStyle = tr(format, args...)+" "+tr("(y/N)"), question
	defer func() { a.msg = "" }()
	for {
		a.draw()
		ev := a.t.wait(nil)
		switch {
		case ev.err != nil:
			return ev.err
		case ev.kind == evResize:
			a.stale = true
		case strings.EqualFold(ev.key, tr("y")):
			return nil
		default:
			return errCancel
		}
	}
}

// form shows a form of ginput on the whole screen. build adds the fields. If the
// user cancels it, it returns errCancel. Esc asks before discarding changes.
func (a *app) form(title, help string, build func(f *ginput.Form)) (map[string]string, error) {
	return a.showForm(title, help, func(f *ginput.Form) {
		f.WithEscConfirm()
		build(f)
	})
}

// showForm is form, but Esc cancels at once.
func (a *app) showForm(title, help string, build func(f *ginput.Form)) (map[string]string, error) {
	for a.t.reading { // the key would be taken from the form; not on Linux nor macOS
		a.msg, a.msgStyle = tr("Press a key to go on"), question
		a.draw()
		if ev := a.t.wait(nil); ev.err != nil {
			return nil, ev.err
		}
		a.msg = ""
	}
	// Each form has its own file: ginput keeps what is typed after the end of
	// one for the next one with the same file, and it could end in another field.
	in, err := a.t.reopen()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	if help == "" {
		help = tr("Enter on the last field: accept")
	}
	f := ginput.NewForm().WithInput(in).WithOutput(a.t.out).WithMessages(formMessages()).WithEscCancel().
		WithHeader(title).WithHeaderColor(ginput.Color(heading.sgr())).
		WithFooter(help + "  ·  " + tr("Tab ↑ ↓: other fields  ·  Esc: cancel")).WithFooterColor(ginput.Color(faint.sgr())).
		WithStatusColor(ginput.Color(question.sgr())).WithOffsetX(1).WithLabelColor(ginput.Color(label.sgr()))
	build(f)
	a.prev = nil
	c := newCanvas(a.t.w, a.t.h)
	a.drawTitle(c)
	c.flush(a.t.out, nil)
	fmt.Fprint(a.t.out, "\033[3;1H\033[?25h")
	defer fmt.Fprint(a.t.out, "\033[?25l")
	values, err := f.Read()
	if errors.Is(err, ginput.ErrInterrupt) || errors.Is(err, ginput.ErrEOF) {
		return nil, errCancel
	}
	return values, err
}

// confirmName makes the user type a name before something that cannot be undone.
// There is nothing to lose in it, so Esc does not ask.
func (a *app) confirmName(title, name string) error {
	_, err := a.showForm(title, "", func(f *ginput.Form) {
		f.Add("name", ginput.New(200).WithPrompt(tr("Type %s to confirm: ", clean(name))))
		f.WithRules("name", ginput.Check(func(v string) error {
			if v != clean(name) {
				return errors.New(tr("It is not the same name"))
			}
			return nil
		}))
	})
	return err
}

// openFile opens a database and shows its tables. If it was open, it closes the
// other one, but only when the new one is right.
func (a *app) openFile(path string, create bool) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if a.isOpen(path) {
		return errors.New(tr("this file is already open"))
	}
	db, readOnly, err := a.openDB(path, create, a.readOnly)
	if isOld(err) {
		return a.convert(path) // and it opens the new file
	}
	if err != nil {
		return err
	}
	if a.db != nil {
		if err := a.close(); err != nil {
			db.Close()
			return err
		}
	}
	a.db, a.path, a.fileRO = db, path, readOnly
	a.times = map[string][]bool{}
	a.screens = a.screens[:1]
	return a.push(&tablesScreen{})
}

// isOpen tells whether path is the file that is open now.
func (a *app) isOpen(path string) bool {
	if a.db == nil {
		return false
	}
	old, err := os.Stat(a.path)
	if err != nil {
		return false
	}
	now, err := os.Stat(path)
	return err == nil && os.SameFile(old, now)
}

// openDB opens a file in the best way that it can be, and tells whether it is only
// for reading.
func (a *app) openDB(path string, create, readOnly bool) (db *goisam.DB, ro bool, err error) {
	// Shared lets the programs that also ask for it work meanwhile.
	opts := goisam.Options{MustExist: !create, Shared: true, ReadOnly: readOnly, BusyTimeout: 5 * time.Second}
	err = a.busy(tr("Opening…"), false, func(context.Context) (err error) {
		db, err = goisam.Open(path, &opts)
		if errors.Is(err, goisam.ErrNoShared) {
			opts.Shared = false
			db, err = goisam.Open(path, &opts)
		}
		if denied(err) && !create { // it may still be possible to read it
			opts.ReadOnly = true
			if db, err = goisam.Open(path, &opts); denied(err) {
				opts.Shared = false // this needs to write in the folder
				db, err = goisam.Open(path, &opts)
			}
		}
		return err
	})
	return db, opts.ReadOnly, err
}

// isOld tells whether a file could not be opened because it has the previous
// version of the format, the only one that goisam converts. ErrVersion is also for
// those before it and for the newer ones: only the text tells them apart.
func isOld(err error) bool {
	return errors.Is(err, goisam.ErrVersion) && strings.Contains(err.Error(), "goisam upgrade")
}

func errReadOnly() error { return errors.New(tr("The file is open only for reading")) }

func denied(err error) bool {
	return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS)
}

func (a *app) close() error {
	if a.db == nil {
		return nil
	}
	err := a.db.Close()
	if err == nil {
		a.db, a.path = nil, ""
	}
	return err
}

// view and update do something within a transaction, showing that it lasts.
func (a *app) view(f func(tx *goisam.Tx) error) error {
	return a.busy(tr("Reading…"), true, func(ctx context.Context) error { return a.db.ViewContext(ctx, f) })
}

func (a *app) update(f func(tx *goisam.Tx) error) error {
	return a.busy(tr("Saving…"), true, func(ctx context.Context) error { return a.db.UpdateContext(ctx, f) })
}

var knownErrors = []struct {
	err  error
	text string
}{
	{context.Canceled, "Stopped"},
	{fs.ErrNotExist, "The file does not exist"},
	{fs.ErrExist, "The file already exists"},
	{fs.ErrPermission, "There is no permission for this file or folder"},
	{goisam.ErrLocked, "Another program has the file open, and not in shared mode"},
	{goisam.ErrBusy, "Another program is writing: try again later"},
	{goisam.ErrNotFound, "The record no longer exists"},
	{goisam.ErrNoTable, "The table no longer exists"},
	{goisam.ErrTableExists, "There is already a table with this name"},
	{goisam.ErrIndexExists, "There is already an index with this name"},
}

// explain returns the text of an error for the user.
func explain(err error) string {
	var c *goisam.ConflictError
	if errors.As(err, &c) {
		var values []string
		for _, v := range c.Values {
			values = append(values, shorten(format(v, false), 40))
		}
		where := clean(c.Table) + "." + clean(strings.Join(c.Fields, ","))
		value := strings.Join(values, ", ")
		switch {
		case errors.Is(c.Err, goisam.ErrDuplicate):
			return tr("There is already a record in %s with %s", where, value)
		case errors.Is(c.Err, goisam.ErrNoRef):
			return tr("%s refers to a record of %s that does not exist: %s", where, clean(c.Ref), value)
		case errors.Is(c.Err, goisam.ErrInUse) && len(values) > 0:
			return tr("It is in use: %s refers to %s", where, value)
		case errors.Is(c.Err, goisam.ErrInUse):
			return tr("It is in use: %s refers to this table", where)
		}
	}
	switch {
	case isOld(err):
		return tr("The file has the previous version of the format: convert it first")
	case errors.Is(err, goisam.ErrVersion) && strings.Contains(err.Error(), "goisam dump"):
		return tr("The file is too old to be converted: dump it with the goisam that made it, and load the dump here")
	case errors.Is(err, goisam.ErrVersion):
		return tr("The file is of a newer version of goisam: update goisam-tui")
	}
	for _, e := range knownErrors {
		if errors.Is(err, e.err) {
			return translate(e.text)
		}
	}
	return firstUpper(clean(strings.TrimPrefix(err.Error(), "goisam: ")))
}
