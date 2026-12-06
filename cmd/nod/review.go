package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/review"
	"github.com/kechol/nod/internal/store"
)

// learnTimeout bounds one learning call.
const learnTimeout = 2 * time.Minute

func runLearn(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, "Usage: nod learn")
		return 2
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
	if err := learnOnce(dir, cfg, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	return 0
}

// newLearnCaller returns the learning model's caller for cfg.Backend: the
// user's own claude -p, or the Messages API with the key from the
// environment.
func newLearnCaller(cfg *config.Config) (judge.Caller, error) {
	if cfg.Backend == config.BackendAPI {
		key, err := judge.ResolveAPIKey(os.Getenv)
		if err != nil {
			return nil, err
		}
		return judge.NewToolCaller(key, cfg.Learn.Model, learnTimeout, learn.ProposeToolSpec(), true), nil
	}
	return judge.NewCLICaller(cfg.Learn.Model, learnTimeout, learn.ProposeToolSpec(), os.Environ())
}

// learnOnce runs nod learn and reports which keys got a proposal.
func learnOnce(dir *store.Dir, cfg *config.Config, stdout, stderr io.Writer) error {
	caller, err := newLearnCaller(cfg)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	l := &learn.Learner{
		Dir:       dir,
		Caller:    caller,
		Limit:     card.MaxExamples,
		MaxChars:  judge.MaxMessageChars,
		Now:       time.Now,
		HardCheck: learn.NewHardChecker(hard.Env{Home: home, DataDir: dir.Root, TmpDir: os.Getenv("TMPDIR")}, cfg.KeyTable(), cfg.HardRules()),
	}
	res, err := l.Run(context.Background())
	if err != nil {
		return err
	}
	for _, k := range res.Proposed {
		fmt.Fprintf(stdout, "Proposed a change to the card of %s.\n", printable(k))
	}
	for _, e := range res.Errors {
		fmt.Fprintf(stderr, "nod: learn: %s\n", printable(e.Error()))
	}
	if len(res.Proposed) == 0 && len(res.Errors) == 0 {
		fmt.Fprintln(stdout, "Nothing new to learn.")
	}
	if len(res.Errors) > 0 {
		return fmt.Errorf("%d keys failed; the learn position was kept, so they are retried next time", len(res.Errors))
	}
	return nil
}

func runReview(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("review", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noLearn := fs.Bool("no-learn", false, "review the existing proposals without running nod learn first")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: nod review [--no-learn]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	dir, err := openDataDir()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	warnChanges(dir, stderr)
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
	}
	if !*noLearn {
		if err := learnOnce(dir, cfg, stdout, stderr); err != nil {
			fmt.Fprintf(stderr, "nod: learning skipped: %v\n", err)
		}
	}
	props, errs := learn.ListProposals(dir.Root)
	for _, e := range errs {
		fmt.Fprintf(stderr, "nod: %s\n", printable(e.Error()))
	}
	if len(props) == 0 {
		fmt.Fprintln(stdout, "No proposals to review.")
		return 0
	}
	s := &review.Session{
		Dir:    dir,
		In:     bufio.NewReader(stdin),
		Out:    stdout,
		Edit:   func(path string) error { return runEditor(path, stderr) },
		Limit:  card.MaxExamples,
		Now:    time.Now,
		Escape: printable,
	}
	sum, err := s.Run(props)
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Approved %d, edited %d, kept %d, rejected %d.\n", sum.Approved, sum.Edited, sum.Skipped, sum.Rejected)
	return 0
}
