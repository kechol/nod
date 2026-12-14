package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hookio"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/store"
)

// newHookFlagSet returns the flag set of nod hook and where it keeps --agent.
func newHookFlagSet() (*flag.FlagSet, *string) {
	fs := newFlagSet("hook")
	return fs, addAgentFlag(fs)
}

// runHook is the entry point the agent calls. It always exits 0 (spec P6).
func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	now := time.Now
	fs, agentFlag := newHookFlagSet()
	err := fs.Parse(args)
	if err == nil && fs.NArg() != 0 {
		err = fmt.Errorf("nod hook takes no arguments but --agent, got %q", fs.Args())
	}
	if err == nil && !slices.Contains(store.Agents, *agentFlag) {
		err = fmt.Errorf("unknown agent %q (want claude or codex)", *agentFlag)
	}
	if err != nil {
		// The arguments choose the data directory, so with wrong ones there
		// is no errors.log to write to.
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 0
	}
	agent := *agentFlag
	logErr := func(err error) { logHookError(stderr, agent, now, err) }
	root, err := store.DefaultRoot(agent)
	if err != nil {
		logErr(err)
		return 0
	}
	dir, err := store.Open(root)
	if err != nil {
		logErr(err)
		return 0
	}
	if os.Getenv(debugDumpEnv) == "1" {
		raw, err := io.ReadAll(stdin)
		if err != nil {
			logErr(fmt.Errorf("read hook input: %w", err))
		}
		if err := dumpHookInput(dir, now(), raw); err != nil {
			logErr(fmt.Errorf("debug dump: %w", err))
		}
		stdin = bytes.NewReader(raw)
	}
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		logErr(err)
		// The hook goes on with the defaults, but removes no events on a
		// retention the user did not choose.
		cfg.RetentionDays = 0
	}
	home, _ := os.UserHomeDir()
	app := &hookio.App{
		Agent: agent, Dir: dir, Config: cfg, Now: now,
		Home: home, TmpDir: os.Getenv("TMPDIR"), Path: os.Getenv("PATH"), CDPATHSet: os.Getenv("CDPATH") != "",
		NewCaller: newJudgeCaller,
		LogError:  logErr,
	}
	return hookio.Run(context.Background(), stdin, stdout, app, logErr)
}

// newJudgeCaller returns the judge's caller for the backend kind.
func newJudgeCaller(kind, model string, timeout time.Duration) (backend.Caller, error) {
	return backend.New(kind, model, timeout, judge.JudgeTool(), false)
}

// logHookError writes err to stderr and, when the data directory of agent is
// usable, to its errors.log.
func logHookError(stderr io.Writer, agent string, now func() time.Time, err error) {
	fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
	root, rerr := store.DefaultRoot(agent)
	if rerr != nil {
		return
	}
	dir, oerr := store.Open(root)
	if oerr != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(oerr.Error()))
		return
	}
	if lerr := dir.LogError(now(), err.Error()); lerr != nil {
		fmt.Fprintf(stderr, "nod: write errors.log: %s\n", printableLines(lerr.Error()))
	}
}
