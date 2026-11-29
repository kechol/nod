package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hookio"
	"github.com/kechol/nod/internal/shell"
)

func runExplain(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cwd := fs.String("cwd", "", "directory the command would run in (default: the current directory)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: nod explain [--cwd DIR] '<command>'")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	command := fs.Arg(0)
	if *cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(stderr, "nod: %v\n", err)
			return 1
		}
		*cwd = wd
	}
	dir, err := openDataDir()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
	}
	home, _ := os.UserHomeDir()
	app := &hookio.App{Dir: dir, Config: cfg, Now: time.Now, Home: home, TmpDir: os.Getenv("TMPDIR"), CDPATHSet: os.Getenv("CDPATH") != ""}
	input, _ := json.Marshal(map[string]string{"command": command})
	ev := app.Evaluate(&hookio.PermissionRequest{
		Common:    hookio.Common{Cwd: *cwd, PermissionMode: "default", HookEventName: hookio.EventPermissionRequest},
		ToolName:  "Bash",
		ToolInput: input,
	})

	p := func(format string, a ...any) {
		fmt.Fprintln(stdout, printable(fmt.Sprintf(format, a...)))
	}
	p("Command: %s", command)
	p("Directory: %s", *cwd)
	if proj := hookio.FindProject(*cwd); proj.Root != "" {
		p("Project root: %s", proj.Root)
	}
	fmt.Fprintln(stdout)
	if len(ev.Units) == 0 {
		p("Units: none")
	} else {
		p("Units:")
	}
	for i, u := range ev.Units {
		key := u.Key
		if key == "" {
			key = "(no command)"
		}
		p("  %d. %s  [%s]", i+1, key, cardState(dir.Root, u))
		p("     argv: %s", strings.Join(u.Argv, " "))
		for _, line := range unitDetails(u) {
			p("     %s", line)
		}
	}
	fmt.Fprintln(stdout)
	if len(ev.Builtin)+len(ev.Config) == 0 {
		p("Hard rules: none")
	} else {
		p("Hard rules:")
		for _, m := range ev.Builtin {
			where := fmt.Sprintf("unit %d", m.Unit+1)
			if m.Unit < 0 {
				where = "whole command"
			}
			p("  %s (%s): %s", m.Rule, where, m.Detail)
		}
		for _, m := range ev.Config {
			kind := "ask"
			if m.Deny {
				kind = "deny"
			}
			where := fmt.Sprintf("unit %d", m.Unit+1)
			if m.Unit < 0 {
				where = "whole command"
			}
			p("  %s (%s, %s): %s", m.Rule, kind, where, m.Detail)
		}
	}
	fmt.Fprintln(stdout)
	p("Result: %s (%s)", ev.Decision, ev.Reason)
	return 0
}

func cardState(root string, u shell.Unit) string {
	if shell.IsTrivial(u) {
		return "trivial, no card needed"
	}
	if _, err := os.Stat(card.Path(root, u.Key)); err == nil {
		return "card: " + card.Slug(u.Key) + ".yaml"
	}
	return "no card"
}

func unitDetails(u shell.Unit) []string {
	var out []string
	var flags []string
	if u.Dynamic {
		flags = append(flags, "dynamic")
	}
	if u.StdinPipe {
		flags = append(flags, "stdin from pipe")
	}
	if u.Background {
		flags = append(flags, "background")
	}
	if len(flags) > 0 {
		out = append(out, "flags: "+strings.Join(flags, ", "))
	}
	if len(u.Via) > 0 {
		out = append(out, "via: "+strings.Join(u.Via, ", "))
	}
	if len(u.Env) > 0 {
		out = append(out, "env: "+strings.Join(u.Env, ", "))
	}
	for _, r := range u.Redirects {
		d := ""
		if r.Dynamic {
			d = " (dynamic)"
		}
		out = append(out, fmt.Sprintf("redirect: %s %s%s", r.Op, r.Target, d))
	}
	cwd := u.EffCwd
	if cwd == "" {
		cwd = "(unknown)"
	}
	out = append(out, "directory: "+cwd)
	return out
}
