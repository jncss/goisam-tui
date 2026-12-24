// The goisam-tui command manages goisam databases in a full-screen terminal
// application: it shows and edits the records, the tables and their definition,
// and checks, copies, dumps, loads and converts the files.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	setLanguage(environmentLanguage())
	colors = environmentColors(os.Getenv)
	fs := flag.NewFlagSet("goisam-tui", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	readOnly := fs.Bool("ro", false, "")
	lang := fs.String("lang", "", "")
	version := fs.Bool("version", false, "")
	err := fs.Parse(args)
	if *lang != "" && !setLanguage(*lang) && err == nil {
		err = errors.New(tr("the languages are %s", "en, ca"))
	}
	if err == nil && fs.NArg() > 1 {
		err = errors.New(tr("only one file can be opened"))
	}
	if err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(stderr, "goisam-tui: %v\n\n", err)
		}
		fmt.Fprintln(stderr, translate(usage))
		return 2
	}
	if *version {
		fmt.Fprintln(stdout, versionLine())
		return 0
	}

	t, err := newTerminal()
	if err != nil {
		fmt.Fprintln(stderr, "goisam-tui:", err)
		return 1
	}
	defer t.restore()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-stop
		t.restore() // what was committed is safe in the file
		os.Exit(1)
	}()

	a := &app{t: t, readOnly: *readOnly}
	if err := a.run(fs.Arg(0)); err != nil {
		t.restore()
		fmt.Fprintln(stderr, "goisam-tui:", err)
		return 1
	}
	return 0
}

const usage = `Usage: goisam-tui [-ro] [-lang en|ca] [file]
       goisam-tui -version

Manages a goisam database. Without a file, it asks for it.
  -ro        opens it only for reading
  -lang      language of the application (by default, that of the system)
  -version   tells the version of the application and that of goisam`
