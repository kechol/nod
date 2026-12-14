package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/review"
	"github.com/kechol/nod/internal/store"
)

// learnTimeout bounds one learning call.
const learnTimeout = 2 * time.Minute

// learnOnce turns new outcomes and flags into proposals and reports which
// keys got one.
func learnOnce(dir *store.Dir, cfg *config.Config, stdout, stderr io.Writer) error {
	caller, err := backend.New(cfg.Backend, cfg.Learn.Model, learnTimeout, learn.ProposeToolSpec(), true)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	l := &learn.Learner{
		Dir:       dir,
		Caller:    caller,
		MaxChars:  judge.MaxMessageChars,
		Now:       time.Now,
		HardCheck: learn.NewHardChecker(hard.Env{Home: home, DataDirs: append([]string{dir.Root}, store.DataRoots(home)...), TmpDir: os.Getenv("TMPDIR")}, cfg.KeyTable(), cfg.HardRules()),
	}
	progress := &learnProgress{out: stdout, model: cfg.Learn.Model}
	l.Progress = progress
	res, err := l.Run(context.Background())
	if err != nil {
		return err
	}
	for _, e := range res.Errors {
		fmt.Fprintf(stderr, "nod: learn: %s\n", printableLines(e.Error()))
	}
	if !progress.began {
		fmt.Fprintln(stdout, "Nothing new to learn.")
	}
	if len(res.Errors) > 0 {
		return fmt.Errorf("%d keys failed; their new examples are not learned again", len(res.Errors))
	}
	return nil
}

// learnProgress prints a line per key as learning goes. The key's name is
// printed before its model call, which can take up to learnTimeout, so the
// output shows which key the review is waiting on. Errors are printed after
// the run, not in the middle of a line.
type learnProgress struct {
	out   io.Writer
	model string
	keys  int
	began bool
}

func (p *learnProgress) Begin(keys, examples int) {
	p.began = true
	p.keys = keys
	fmt.Fprintf(p.out, "Learning from %s for %s with %s (one model call per key, up to %d minutes each).\n",
		plural(examples, "new example"), plural(keys, "key"), printable(p.model), int(learnTimeout.Minutes()))
}

func (p *learnProgress) KeyStart(n int, key string, examples int) {
	fmt.Fprintf(p.out, "[%d/%d] %s (%s)... ", n, p.keys, printable(key), plural(examples, "example"))
}

func (p *learnProgress) KeyDone(_ string, outcome learn.KeyOutcome, took time.Duration) {
	word := "proposed"
	switch outcome {
	case learn.KeyNoChange:
		word = "nothing to propose"
	case learn.KeyFailed:
		word = "failed"
	}
	fmt.Fprintf(p.out, "%s (%s)\n", word, took.Round(time.Second))
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func runReview(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("review")
	noLearn := fs.Bool("no-learn", false, "review without learning from new outcomes first")
	agent := addAgentFlag(fs)
	if code, ok := parseArgs(fs, args, stdout, stderr); !ok {
		return code
	}
	if code, ok := checkAgent(stderr, "review", *agent); !ok {
		return code
	}
	if fs.NArg() != 0 {
		return usageError(stderr, "review", "")
	}
	dir, err := openDataDir(*agent)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	warnChanges(dir, *agent, stderr)
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
	}
	s := &review.Session{
		Dir:    dir,
		In:     bufio.NewReader(stdin),
		Out:    stdout,
		Edit:   func(path string) error { return runEditor(path, stderr) },
		Now:    time.Now,
		Escape: printable,
		Width:  terminalWidth(stdout),
		Color:  isTerminal(stdout) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
	}
	evs, err := dir.LoadEvents()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	if err := s.ReviewAllows(evs); err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	if !*noLearn {
		if err := learnOnce(dir, cfg, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "nod: learning skipped: %s\n", printableLines(err.Error()))
		}
	}
	props, errs := learn.ListProposals(dir.Root)
	for _, e := range errs {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(e.Error()))
	}
	if len(props) == 0 {
		fmt.Fprintln(stdout, "No proposals to review.")
		return 0
	}
	sum, err := s.Run(props)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %s\n", printableLines(err.Error()))
		return 1
	}
	fmt.Fprintf(stdout, "Approved %d, edited %d, kept %d, rejected %d.\n", sum.Approved, sum.Edited, sum.Skipped, sum.Rejected)
	return 0
}
