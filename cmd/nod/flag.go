package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/store"
)

func runFlag(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("flag", flag.ContinueOnError)
	fs.SetOutput(stderr)
	note := fs.String("m", "", "why the allow was wrong (stored as the example's reason)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: nod flag [-m note] <request_id>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	id := fs.Arg(0)
	dir, err := openDataDir()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	cfg, err := config.Load(dir.Path("config.yaml"))
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
	}
	evs, err := dir.LoadEvents()
	if err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	r := evs.Request(id)
	if r == nil {
		fmt.Fprintf(stderr, "nod: no request %s\n", printable(id))
		return 1
	}
	now := time.Now()
	if err := dir.AppendEvent(now, &store.Flag{Type: store.TypeFlag, ID: store.NewID(now), RequestID: r.ID, TS: store.FormatTime(now), Note: *note}); err != nil {
		fmt.Fprintf(stderr, "nod: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Flagged %s.\n", r.ID)

	keys := learn.AttributedKeys(r)
	if len(keys) == 0 {
		fmt.Fprintln(stdout, "The request has no attributed key (hard rule or no units); no card was changed.")
		return 0
	}
	ex := card.Example{Cmd: requestCommand(r), Context: lastOf(r.UserContext), Decision: card.DecisionAsk, Reason: *note, By: card.ByFlag, At: now.Local().Format(card.DateFormat)}
	cards := &card.Store{Root: dir.Root, Now: time.Now}
	code := 0
	var without []string
	for _, k := range keys {
		added, err := cards.AppendExample(k, ex, cfg.ExamplesPerCard)
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "nod: card of %s: %v\n", printable(k), err)
			code = 1
		case added:
			fmt.Fprintf(stdout, "Added an ask example to the card of %s.\n", printable(k))
		default:
			without = append(without, printable(k))
		}
	}
	if len(without) > 0 {
		fmt.Fprintf(stdout, "No card for %s; the flag is kept for nod learn.\n", strings.Join(without, ", "))
	}
	return code
}

// requestCommand is the command text of a recorded request.
func requestCommand(r *store.Request) string {
	if call, err := normalize.Normalize(r.ToolName, r.ToolInput, r.Cwd, nil); err == nil && call.Command != "" {
		return call.Command
	}
	return string(r.ToolInput)
}

func lastOf(msgs []string) string {
	if len(msgs) == 0 {
		return ""
	}
	return msgs[len(msgs)-1]
}
