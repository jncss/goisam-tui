# goisam-tui

[![CI](https://github.com/jncss/goisam-tui/actions/workflows/ci.yml/badge.svg)](https://github.com/jncss/goisam-tui/actions/workflows/ci.yml)

**English** · [Català](README.ca.md)

Full-screen terminal application to manage [goisam](https://github.com/jncss/goisam)
databases: it opens any file, without knowing its Go structs.

![The records of a table, in the order of the name and only those of a city, with one selected and the keys below](docs/records-en.png)

- **Records**: browse tables of any size, filter by any field, sort by any index, add, edit,
  copy and delete, and follow the references between tables in both directions.
- **Structure**: make, rename, empty and delete tables; add, rename and delete fields and
  indexes; set references.
- **File**: check, back up, restore and compact; dump to JSON and load it; convert the files of
  the previous version of the format.

The forms are made with [ginput](https://github.com/jncss/ginput).

## Installation

It needs Go 1.26 or later.

```bash
go install github.com/jncss/goisam-tui@latest
```

```
goisam-tui [-ro] [-lang en|ca] [file]
goisam-tui -version
```

| Option | |
|---|---|
| `-ro` | Open the file only for reading |
| `-lang` | `en` or `ca`. By default, the language of the system if it is one of them |
| `-version` | Tell the version of the application and that of goisam. They are also in the first menu, in the help and in the information of the file |

The colours are those that the terminal has, and can be read on a dark or a light background. With the
variable [`NO_COLOR`](https://no-color.org) there are none.

Without a file, it starts with a menu to open one, make a new one, convert an old one, dump one,
load a dump or restore a backup.

## Convert, dump and load

They are in that first menu and, with a file open, in the one of `m`.

- **Convert an old file** makes a new file from one with the previous version of the format, which
  goisam no longer opens. The old one is not touched. Opening such a file also offers it.
- **Dump** writes all the tables, or one, as JSON, with one record per line.
- **Load** adds a dump to the open file or, from the first menu, makes a new file with it. Either all
  of it is loaded or nothing is.

They do the same as `goisam upgrade`, `goisam dump` and `goisam load`, and the dumps are the same. If a
file is too old to be converted, dump it with the goisam that made it and load the dump here.

## Keys

`?` shows those of each screen. In all of them, `Esc` goes back, `F5` reads the data again
and `q` quits. In the forms, `Esc` cancels, or closes the list if there is one open.
If something has changed, it asks for a second `Esc` before discarding it.

| Tables | | Records | |
|---|---|---|---|
| `Enter` | Records | `Enter` | Show the whole record |
| `s` | Structure | `a` `e` `c` `d` | Add, edit, copy, delete |
| `a` | New table | `f` `F` | Add a filter, remove them all |
| `n` | Rename | `o` `r` | Choose the order, reverse it |
| `x` | Empty | `g` | Records that refer to this one |
| `d` | Delete | `t` | Show the field as a date, or as a number |
| `m` | File menu | `←` `→` | Select a field |

In a record, `Enter` on a reference shows the other record, and `←` `→` the previous and next one.

In the structure, `a` adds a field, `i` an index, `n` renames, `d` deletes, `l` sets a reference and `t`
marks an `int64` field as a date, or removes the mark.

## Good to know

- **Other programs.** The file is opened in
  [shared mode](https://github.com/jncss/goisam/blob/master/docs/en/07-file.md), so programs that
  also use `Options.Shared` can work at the same time. If a program has it open without `Shared`, it
  cannot be opened here, and the other way round. A `-readers` file stays next to the database.
- **Changes are saved at once**, each one in its transaction. If another program has changed a record
  since it was shown, it is not overwritten or deleted.
- **There is no undo.** To empty or delete a table, or delete a field, its name has to be typed.
- **`Validate` is not called**: the rules that a program has in its Go structs are not known here.
- **Dates** are in UTC. goisam stores them as `int64`, and since 0.18 the file marks which fields are
  dates. Those without the mark are shown as dates if all their values look like one. In the structure,
  `t` changes the mark, which other programs also see; in the records, only how they are shown. If a Go
  program opens the table with a struct, the mark goes back to what the struct says.
- **The long operations** can be stopped with `Esc`. Those that make a file leave none halfway.
- **NULL and empty texts.** In a field that can be NULL, nothing at all is NULL and `""` is an empty text.
- **Texts with line breaks** or other control characters are edited with `\n` and the like.
- The primary key of a record cannot be edited: make a copy and delete the old one.
- New tables have a key of one field. Those with composite keys can be used, but not made here.

## Tests

```bash
go test -race ./...
```

Those that use the whole application, on a pseudo-terminal, only run on Linux.

`make check` does all the checks of the CI, and `make help` shows the rest: build, run, install…

## License

[MIT](LICENSE)
