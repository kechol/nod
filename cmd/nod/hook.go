package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hookio"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/store"
)

// runHook is the entry point Claude Code calls. It always exits 0 (spec P6).
func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	now := time.Now
	if len(args) != 0 {
		logHookError(stderr, now, fmt.Errorf("nod hook takes no arguments, got %q", args))
		return 0
	}
	logErr := func(err error) { logHookError(stderr, now, err) }
	root, err := store.DefaultRoot()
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
		Dir: dir, Config: cfg, Now: now,
		Home: home, TmpDir: os.Getenv("TMPDIR"), CDPATHSet: os.Getenv("CDPATH") != "",
		NewCaller: newJudgeCaller,
		LogError:  logErr,
	}
	return hookio.Run(context.Background(), stdin, stdout, app, logErr)
}

// newJudgeCaller returns the caller of backend: the Messages API with the
// key from the hook's environment, or the user's own claude -p.
func newJudgeCaller(backend, model string, timeout time.Duration) (judge.Caller, error) {
	if backend == config.BackendAPI {
		key, err := judge.ResolveAPIKey(os.Getenv)
		if err != nil {
			return nil, err
		}
		return judge.NewAnthropicCaller(key, model, timeout), nil
	}
	return judge.NewCLICaller(model, timeout, judge.JudgeTool(), os.Environ())
}

// logHookError writes err to stderr and, when the data directory is usable,
// to errors.log.
func logHookError(stderr io.Writer, now func() time.Time, err error) {
	fmt.Fprintf(stderr, "nod: %v\n", err)
	root, rerr := store.DefaultRoot()
	if rerr != nil {
		return
	}
	dir, oerr := store.Open(root)
	if oerr != nil {
		fmt.Fprintf(stderr, "nod: %v\n", oerr)
		return
	}
	if lerr := dir.LogError(now(), err.Error()); lerr != nil {
		fmt.Fprintf(stderr, "nod: write errors.log: %v\n", lerr)
	}
}
