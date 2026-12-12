package learn

import (
	"sort"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/store"
)

// Example is one piece of evidence for a key: a settled outcome or a flag.
type Example struct {
	EventID     string // the outcome or flag event
	RequestID   string
	Tool        string // tool_name of the request
	Cwd         string // where the request ran
	ProjectRoot string
	Cmd         string
	Context     string
	Decision    string // allow or ask
	Reason      string
	By          string // user or flag
	At          string // YYYY-MM-DD
}

// Batch is the new evidence for one key.
type Batch struct {
	Key      string
	Examples []Example
	Allowed  int
	Denied   int // user denials and flags
}

// Collect gathers the outcome and flag events after position (spec §9.1 step
// 1) and groups them by attributed key. Unknown outcomes, outcomes of
// requests the judge had already allowed, and requests attributed to no key
// (hard rules) carry nothing new and are left out. It returns the batches in
// key order and the ID of the last event it looked at, which becomes the new
// position once the proposals are saved.
func Collect(evs *store.Events, position string) (batches []Batch, last string) {
	type item struct {
		id string
		ex Example
		r  *store.Request
	}
	requests := make(map[string]*store.Request, len(evs.Requests))
	for _, r := range evs.Requests {
		if _, ok := requests[r.ID]; !ok {
			requests[r.ID] = r
		}
	}
	var items []item
	for _, o := range evs.OutcomeList {
		if o.ID <= position {
			continue
		}
		r := requests[o.RequestID]
		ex := Example{EventID: o.ID, RequestID: o.RequestID, By: card.ByUser, At: dateOf(o.TS)}
		switch o.Outcome {
		case store.OutcomeUserAllowed:
			if r != nil && judgeAllowed(r) {
				ex.Decision = ""
			} else {
				ex.Decision = card.DecisionAllow
			}
		case store.OutcomeUserDenied:
			ex.Decision = card.DecisionAsk
			if o.DenyReason != nil {
				ex.Reason = *o.DenyReason
			}
		}
		items = append(items, item{o.ID, ex, r})
	}
	for _, f := range evs.Flags {
		if f.ID <= position {
			continue
		}
		items = append(items, item{f.ID, Example{EventID: f.ID, RequestID: f.RequestID, Decision: card.DecisionAsk, Reason: f.Note, By: card.ByFlag, At: dateOf(f.TS)}, requests[f.RequestID]})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].id < items[j].id })

	byKey := map[string]*Batch{}
	for _, it := range items {
		if it.id > last {
			last = it.id
		}
		if it.ex.Decision == "" || it.r == nil {
			continue
		}
		ex := it.ex
		ex.Cmd = CommandText(it.r)
		ex.Tool = it.r.ToolName
		ex.Cwd = it.r.Cwd
		ex.ProjectRoot = it.r.Repo
		if ex.ProjectRoot == "" {
			ex.ProjectRoot = it.r.Cwd
		}
		if n := len(it.r.UserContext); n > 0 {
			ex.Context = it.r.UserContext[n-1]
		}
		for _, k := range it.r.AttributedKeys() {
			b := byKey[k]
			if b == nil {
				b = &Batch{Key: k}
				byKey[k] = b
			}
			b.Examples = append(b.Examples, ex)
			if ex.Decision == card.DecisionAllow {
				b.Allowed++
			} else {
				b.Denied++
			}
		}
	}
	for _, b := range byKey {
		batches = append(batches, *b)
	}
	sort.Slice(batches, func(i, j int) bool { return batches[i].Key < batches[j].Key })
	if last == "" {
		last = position
	}
	return batches, last
}

// judgeAllowed reports a request the judge had already allowed.
func judgeAllowed(r *store.Request) bool {
	return r.Judge != nil && r.Judge.Allowed
}

// CommandText is the command of a recorded request, as an example shows it.
func CommandText(r *store.Request) string {
	if call, err := normalize.Normalize(r.ToolName, r.ToolInput, r.Cwd, nil); err == nil && call.Command != "" {
		return call.Command
	}
	return string(r.ToolInput)
}

func dateOf(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Now().Local().Format(card.DateFormat)
	}
	return t.Local().Format(card.DateFormat)
}

// Position returns the learn position from state.json.
func Position(dir *store.Dir) (string, error) {
	s, err := dir.LoadState()
	if err != nil {
		return "", err
	}
	return s.LearnPosition, nil
}

// Advance moves the learn position forward to pos; it never moves back.
func Advance(dir *store.Dir, pos string) error {
	return dir.UpdateState(func(s *store.State) error {
		if pos > s.LearnPosition {
			s.LearnPosition = pos
		}
		return nil
	})
}
