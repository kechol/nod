---
paths:
  - "cmd/nod/**"
  - "internal/review/**"
  - "internal/stats/**"
---

# Commands and terminal output

Every command, its flags, its output and its exit status are in `docs/commands.md`.

- **R-072** Put each command in `cmd/nod/<name>.go` with its tests in `<name>_test.go`, and register it in `commands()`. (cmd/nod/main.go)
- **R-073** Give each command stdin, stdout and stderr as `io.Reader` and `io.Writer`; only `main` uses `os.Stdin`, `os.Stdout` and `os.Stderr`. (cmd/nod/main.go)
- **R-074** (Retired, see R-095) Parse flags with `flag.NewFlagSet(name, flag.ContinueOnError)`, its output set to stderr and a `Usage` that prints `Usage: nod …`. (D-010; cmd/nod/log.go, cmd/nod/review.go)
- **R-075** Exit 0 when done, 1 on an error and 2 on wrong arguments, as `docs/commands.md` ("Exit status") says. (docs/commands.md; cmd/nod/main.go)
- **R-076** (Retired, see R-094) Write results to stdout, and usage, errors and warnings to stderr, starting an error line with `nod: `. (cmd/nod/log.go, cmd/nod/review.go, cmd/nod/gc.go)
- **R-077** Escape text that came from a recorded command, a user message, a card, a proposal or the data directory before printing it: with `printable` in `cmd/nod` (`printableLines` for an error message, which keeps its line breaks and indents the lines after the first), and with `Session.esc` in `internal/review`. (D-094; cmd/nod/display.go, internal/review/review.go)
- **R-078** Color output only when stdout is a terminal, `NO_COLOR` is empty and `TERM` is not `dumb`, and apply color after escaping and cutting to the terminal width. (D-094; cmd/nod/review.go, internal/review/review.go)
- **R-079** Use `isTerminal` to tell a person from an agent. Only a person at a terminal may settle a warning or record a file as the user's. (spec §10.2; D-090; cmd/nod/tty.go, cmd/nod/init.go)
- **R-094** (Retired, see R-096) Write results to stdout, and usage, errors and warnings to stderr, starting an error line with `nod: `. `nod explain` is the exception: a problem met while evaluating is part of its result, shown on stdout as an `Error:` line. (docs/commands.md "nod explain"; cmd/nod/log.go, cmd/nod/review.go, cmd/nod/explain.go)
- **R-095** Parse arguments with `newFlagSet` and `parseArgs`, report wrong arguments with `usageError`, and keep a command's usage line in `commands()`. Name an option's value in backquotes in its usage text, such as "at most `N` requests". (D-010, D-096; cmd/nod/usage.go, cmd/nod/main.go)
- **R-096** (Retired, see R-098) Write results, and the help a person asked for with `-h`, `--help` or `nod help`, to stdout. Write the usage after wrong arguments, errors and warnings to stderr, starting an error line with `nod: `. `nod explain` is the exception: a problem met while evaluating is part of its result, shown on stdout as an `Error:` line. (docs/commands.md; cmd/nod/usage.go, cmd/nod/log.go, cmd/nod/explain.go)
- **R-098** Write results, and the help a person asked for with `-h`, `--help` or `nod help`, to stdout. Write the usage after wrong arguments, errors and warnings to stderr, starting an error line with `nod: `. `nod explain` is the exception: a problem met while evaluating is part of its result, shown on stdout as an `Error:` line. `nod init` writes the setup prompt alone to stdout, so that piping it copies the prompt whole, and what it did with `config.yaml` to stderr. (docs/commands.md; D-100; cmd/nod/usage.go, cmd/nod/log.go, cmd/nod/explain.go, cmd/nod/init.go)
