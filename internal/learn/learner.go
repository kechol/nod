// Package learn turns settled outcomes into card change proposals (spec §9.1).
package learn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/store"
)

// Learner turns new outcomes and flags into proposals (spec §9.1).
type Learner struct {
	Dir      *store.Dir
	Caller   backend.Caller
	MaxChars int // characters kept of each user message
	Now      func() time.Time
	// HardCheck runs the hard rules on an example; allow rules that rest only
	// on matching examples are dropped. It must be set.
	HardCheck HardChecker
	// Progress, when set, hears about each key as it is learned.
	Progress Progress
}

// Progress hears how a learning run goes, one key at a time, so that a
// command can show it while the model calls run.
type Progress interface {
	// Begin is called once before the first key, only when there are keys.
	Begin(keys, examples int)
	// KeyStart is called before a key is learned; n counts from 1.
	KeyStart(n int, key string, examples int)
	// KeyDone is called after a key is learned.
	KeyDone(key string, outcome KeyOutcome, took time.Duration)
}

// KeyOutcome is how learning one key ended.
type KeyOutcome int

const (
	KeyProposed KeyOutcome = iota // a proposal was written
	KeyNoChange                   // every new example was rejected before; nothing was written
	KeyFailed                     // the key failed; its error is in RunResult.Errors
)

// RunResult reports one learn run.
type RunResult struct {
	Proposed []string // keys whose proposal was written
	Errors   []error  // per-key failures; their new examples are not learned again
}

// Run collects the events after the learn position, writes one proposal per
// key and advances the position past every event it read, also when a key
// failed (D-087): holding it back would learn the keys that succeeded again on
// every run, as long as one key keeps failing.
func (l *Learner) Run(ctx context.Context) (*RunResult, error) {
	pos, err := Position(l.Dir)
	if err != nil {
		return nil, err
	}
	evs, err := l.Dir.LoadEvents()
	if err != nil {
		return nil, err
	}
	batches, last := Collect(evs, pos)
	res := &RunResult{}
	if l.Progress != nil && len(batches) > 0 {
		examples := 0
		for _, b := range batches {
			examples += len(b.Examples)
		}
		l.Progress.Begin(len(batches), examples)
	}
	for i, b := range batches {
		start := l.now()
		if l.Progress != nil {
			l.Progress.KeyStart(i+1, b.Key, len(b.Examples))
		}
		outcome := KeyProposed
		written, err := l.propose(ctx, b)
		switch {
		case err != nil:
			res.Errors = append(res.Errors, fmt.Errorf("%s: %w", b.Key, err))
			outcome = KeyFailed
		case written:
			res.Proposed = append(res.Proposed, b.Key)
		default:
			outcome = KeyNoChange
		}
		if l.Progress != nil {
			l.Progress.KeyDone(b.Key, outcome, l.now().Sub(start))
		}
	}
	if err := Advance(l.Dir, last); err != nil {
		return res, err
	}
	return res, nil
}

func (l *Learner) now() time.Time {
	if l.Now == nil {
		return time.Now()
	}
	return l.Now()
}

// propose writes the proposal of one key and reports whether it wrote one. An
// unprocessed proposal for the key is rebuilt with its evidence and the new
// evidence combined.
func (l *Learner) propose(ctx context.Context, b Batch) (bool, error) {
	current, err := (&card.Store{Root: l.Dir.Root}).Load(b.Key)
	if err != nil {
		return false, err
	}
	existing, err := LoadProposal(l.Dir.Root, b.Key)
	if err != nil {
		return false, err
	}
	var evidence []Evidence
	if existing != nil {
		evidence = existing.Evidence
	}
	st, err := l.Dir.LoadState()
	if err != nil {
		return false, err
	}
	rejected := map[string]bool{}
	for _, id := range st.Rejected[b.Key] {
		rejected[id] = true
	}
	var fresh []Example
	for _, e := range b.Examples {
		if !rejected[e.EventID] {
			fresh = append(fresh, e)
		}
	}
	evidence = mergeEvidence(evidence, fresh)
	if len(evidence) == 0 {
		return false, nil
	}
	prompt, members, err := BuildPrompt(b.Key, current, evidenceExamples(evidence), l.MaxChars)
	if err != nil {
		return false, err
	}
	raw, err := l.Caller.Call(ctx, prompt)
	if err != nil {
		return false, err
	}
	var out Proposed
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		return false, fmt.Errorf("decode learning output: %w", err)
	}
	if l.HardCheck == nil {
		return false, fmt.Errorf("learner has no hard rule check")
	}
	// based_on numbers the prompt's examples; the post-check reads every
	// piece of evidence each of them stands for.
	for i, r := range out.Allow {
		var nums []int
		for _, n := range r.BasedOn {
			if n >= 1 && n <= len(members) {
				nums = append(nums, members[n-1]...)
			}
		}
		out.Allow[i].BasedOn = nums
	}
	allow, dropped := PostCheck(out.Allow, current, evidenceExamples(evidence), l.HardCheck)
	next := card.Card{Key: b.Key, Allow: allow, Ask: clean(out.Ask), Notes: strings.TrimSpace(out.Notes)}
	if current != nil {
		next.Examples = append(next.Examples, current.Examples...)
	}
	for _, e := range evidence {
		// A flag or a denial with a reason already added its example to the
		// card when it happened.
		ex := card.Example{Cmd: e.Cmd, Context: e.Context, Decision: e.Decision, Reason: e.Reason, By: e.By, At: e.At}
		if !next.HasExample(ex) {
			next.AddExample(ex, card.MaxExamples)
		}
	}
	next.TrimExamples(card.MaxExamples)
	p := &Proposal{Key: b.Key, Summary: strings.TrimSpace(out.Summary), Card: next, Evidence: evidence, Counts: countEvidence(evidence), Dropped: dropped, CreatedAt: l.now().Local().Format(card.DateFormat)}
	if err := SaveProposal(l.Dir.Root, p); err != nil {
		return false, err
	}
	return true, nil
}

// mergeEvidence appends the new examples that are not already in have.
func mergeEvidence(have []Evidence, examples []Example) []Evidence {
	seen := map[string]bool{}
	for _, e := range have {
		seen[e.EventID] = true
	}
	out := append([]Evidence(nil), have...)
	for _, e := range examples {
		if seen[e.EventID] {
			continue
		}
		seen[e.EventID] = true
		out = append(out, Evidence(e))
	}
	return out
}

func evidenceExamples(ev []Evidence) []Example {
	out := make([]Example, 0, len(ev))
	for _, e := range ev {
		out = append(out, Example(e))
	}
	return out
}

func countEvidence(ev []Evidence) Counts {
	var c Counts
	for _, e := range ev {
		if e.Decision == card.DecisionAllow {
			c.Allowed++
		} else {
			c.Denied++
		}
	}
	return c
}

func clean(rules []string) []string {
	var out []string
	for _, r := range rules {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// Reject records the evidence of p as rejected and removes the proposal.
func Reject(dir *store.Dir, p *Proposal) error {
	err := dir.UpdateState(func(s *store.State) error {
		if s.Rejected == nil {
			s.Rejected = map[string][]string{}
		}
		have := map[string]bool{}
		for _, id := range s.Rejected[p.Key] {
			have[id] = true
		}
		for _, e := range p.Evidence {
			if !have[e.EventID] {
				s.Rejected[p.Key] = append(s.Rejected[p.Key], e.EventID)
				have[e.EventID] = true
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return RemoveProposal(dir.Root, p.Key)
}
