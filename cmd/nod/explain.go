package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hookio"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

func runExplain(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("explain")
	cwd := fs.String("cwd", "", "explain the command as run in `DIR` (default: the current directory)")
	withJudge := fs.Bool("judge", false, "also ask the judge, in any mode, without your recent messages (one model call)")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if code, ok := checkAgent(stderr, "explain", *agent); !ok {
		return code
	}
	switch fs.NArg() {
	case 0:
		return usageError(stderr, "explain", "give the command to explain")
	case 1:
	default:
		return usageError(stderr, "explain", "give the command as one argument, in quotes")
	}
	command := fs.Arg(0)
	if *cwd == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
			return 1
		}
		*cwd = wd
	}
	dir, err := openDataDir(*agent)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
	}
	home, _ := os.UserHomeDir()
	app := &hookio.App{Agent: *agent, Dir: dir, Config: cfg, Now: time.Now, Home: home, TmpDir: os.Getenv("TMPDIR"), Path: os.Getenv("PATH"), CDPATHSet: os.Getenv("CDPATH") != "", NewCaller: newJudgeCaller}
	input, _ := json.Marshal(map[string]string{"command": command})
	ev := app.Evaluate(context.Background(), &hookio.PermissionRequest{
		Common:    hookio.Common{Cwd: *cwd, PermissionMode: "default", HookEventName: hookio.EventPermissionRequest},
		ToolName:  "Bash",
		ToolInput: input,
	}, *withJudge)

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
			where := fmt.Sprintf("unit %d", m.Unit+1)
			if m.Unit < 0 {
				where = "whole command"
			}
			p("  %s (configured, %s): %s", m.Rule, where, m.Detail)
		}
	}
	if *withJudge {
		fmt.Fprintln(stdout)
		printJudge(p, ev.Judge, cfg.Mode)
	}
	for _, err := range ev.Errs {
		fmt.Fprintln(stdout, "Error: "+printableLines(err.Error()))
	}
	fmt.Fprintln(stdout)
	p("Result: %s (%s)", ev.Decision, ev.Reason)
	return 0
}

// printJudge shows the judge's answer for explain --judge; rec is nil when
// the flow ended before the judge.
func printJudge(p func(string, ...any), rec *store.JudgeRecord, mode string) {
	if rec == nil {
		p("Judge: not called")
		return
	}
	head := fmt.Sprintf("Judge (%s, %d ms)", rec.Model, rec.LatencyMS)
	switch {
	case rec.Error != "":
		p("%s: error: %s", head, rec.Error)
		return
	case rec.Allowed:
		p("%s: allow", head)
	default:
		p("%s: ask", head)
	}
	for _, u := range rec.Units {
		line := fmt.Sprintf("  %s: %s", u.Key, u.Decision)
		if u.MatchedAllow != nil {
			line += fmt.Sprintf(", allow rule %d", *u.MatchedAllow)
		}
		if u.Reason != "" {
			line += ": " + u.Reason
		}
		if u.Problem != "" {
			line += " (nod: " + u.Problem + ")"
		}
		p("%s", line)
	}
	if mode == config.ModeRecord {
		p("  The hook does not call the judge in record mode.")
	}
}

func cardState(root string, u shell.Unit) string {
	if shell.IsTrivial(u) {
		return "trivial, no card needed"
	}
	c, err := (&card.Store{Root: root}).Load(u.Key)
	if err != nil {
		return "card: " + card.Slug(u.Key) + ".yaml, not valid"
	}
	if c != nil {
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
