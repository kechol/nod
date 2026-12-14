package learn

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/store"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if got != string(want) {
		t.Fatalf("%s differs from %s:\n%s", name, path, got)
	}
}

func TestGoldenLearnPrompt(t *testing.T) {
	current, err := card.Parse([]byte("key: git push\nallow:\n  - Push a work branch to origin\nask: []\nexamples:\n  - { cmd: git push -u origin feat/a, decision: allow, by: user, at: 2026-11-20 }\n"))
	if err != nil {
		t.Fatal(err)
	}
	evidence := []Example{
		{EventID: "E1", Cmd: "git push -u origin feat/login", Context: "push so I can open a PR", Decision: "allow", By: "user", At: "2026-11-28"},
		{EventID: "E2", Cmd: "git push origin feat/login --force", Context: "I rebased", Decision: "ask", Reason: "No force push; use a new branch instead", By: "user", At: "2026-11-29"},
		{EventID: "E3", Cmd: "git push upstream main", Decision: "ask", Reason: "upstream is not ours", By: "flag", At: "2026-11-30"},
	}
	p, _, err := BuildPrompt("git push", current, evidence, 500)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "learn_prompt", "=== system ===\n"+p.System+"\n=== user ===\n"+p.User+"\n")
	for _, s := range []string{"E1", "2026-11-2", "event_id", `"by"`} {
		if strings.Contains(p.User, s) {
			t.Errorf("prompt contains bookkeeping %q", s)
		}
	}
	for _, s := range []string{"narrowest generalization", "Never widen", "keep its wording", "Never put into allow anything"} {
		if !strings.Contains(p.System, s) {
			t.Errorf("system prompt lacks %q", s)
		}
	}
}

func TestGoldenLearnPromptWithoutCard(t *testing.T) {
	p, _, err := BuildPrompt("make test", nil, []Example{{Cmd: "make test", Decision: "allow", By: "user"}}, 500)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "learn_prompt_no_card", p.User+"\n")
}

// recordingCaller returns its answer and keeps the prompts it was given.
type recordingCaller struct {
	answer  string
	err     error
	prompts []backend.Prompt
}

func (c *recordingCaller) Call(_ context.Context, p backend.Prompt) (json.RawMessage, error) {
	c.prompts = append(c.prompts, p)
	return json.RawMessage(c.answer), c.err
}

const proposeAnswer = `{"allow":[{"rule":"Push a work branch other than main to origin","based_on":[1]},{"rule":" ","based_on":[]}],"ask":["Anything with --force"],"notes":"Learned from 2 examples","summary":"Added an ask rule for force pushes."}`

func learnDir(t *testing.T) *store.Dir {
	t.Helper()
	d, err := store.Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func writeEvents(t *testing.T, d *store.Dir, evs ...any) {
	t.Helper()
	for _, ev := range evs {
		if err := d.AppendEvent(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), ev); err != nil {
			t.Fatal(err)
		}
	}
}

func newLearner(d *store.Dir, c backend.Caller) *Learner {
	return &Learner{Dir: d, Caller: c, MaxChars: 500, Now: func() time.Time { return time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local) },
		HardCheck: NewHardChecker(hard.Env{Home: "/home/u", DataDirs: []string{d.Root}}, nil, nil)}
}

func pushRequests() []any {
	r1 := bashReq("R1", "git push -u origin feat", "no_card:git push", "git push")
	r1.MissingCards = []string{"git push"}
	r2 := bashReq("R2", "git push --force origin feat", "no_card:git push", "git push")
	r2.MissingCards = []string{"git push"}
	return []any{r1, r2, outcomeEv("E1", "R1", "user_allowed", ""), outcomeEv("E2", "R2", "user_denied", "no force pushes")}
}

func TestLearnWritesProposal(t *testing.T) {
	d := learnDir(t)
	writeEvents(t, d, pushRequests()...)
	c := &recordingCaller{answer: proposeAnswer}
	res, err := newLearner(d, c).Run(context.Background())
	if err != nil || len(res.Errors) != 0 || len(res.Proposed) != 1 || res.Proposed[0] != "git push" {
		t.Fatalf("result = %+v, %v", res, err)
	}
	if len(c.prompts) != 1 || !strings.Contains(c.prompts[0].User, "no force pushes") {
		t.Fatalf("prompts = %+v", c.prompts)
	}
	p, err := LoadProposal(d.Root, "git push")
	if err != nil || p == nil {
		t.Fatalf("proposal = %+v, %v", p, err)
	}
	if p.Counts != (Counts{Allowed: 1, Denied: 1}) || len(p.Evidence) != 2 || p.Evidence[0].EventID != "E1" || p.Evidence[1].Reason != "no force pushes" {
		t.Fatalf("evidence = %+v counts = %+v", p.Evidence, p.Counts)
	}
	if strings.Join(p.Card.Allow, "|") != "Push a work branch other than main to origin" || p.Card.Ask[0] != "Anything with --force" || p.Summary == "" || p.CreatedAt != "2026-11-30" {
		t.Fatalf("card = %+v", p)
	}
	if len(p.Card.Examples) != 2 || p.Card.Examples[1].Decision != "ask" {
		t.Fatalf("card examples = %+v", p.Card.Examples)
	}
	if fi, err := os.Stat(ProposalPath(d.Root, "git push")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("proposal file: %v %v", fi, err)
	}
	if pos, _ := Position(d); pos != "E2" {
		t.Fatalf("position = %q", pos)
	}
	// Nothing new: no call, nothing rewritten.
	res, _ = newLearner(d, c).Run(context.Background())
	if len(res.Proposed) != 0 || len(c.prompts) != 1 {
		t.Fatalf("second run: %+v, %d calls", res, len(c.prompts))
	}
}

func TestLearnRebuildsExistingProposal(t *testing.T) {
	d := learnDir(t)
	writeEvents(t, d, pushRequests()...)
	c := &recordingCaller{answer: proposeAnswer}
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	r3 := bashReq("R3", "git push origin fix", "no_card:git push", "git push")
	r3.MissingCards = []string{"git push"}
	writeEvents(t, d, r3, outcomeEv("E3", "R3", "user_allowed", ""))
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ := LoadProposal(d.Root, "git push")
	if len(p.Evidence) != 3 || p.Counts != (Counts{Allowed: 2, Denied: 1}) {
		t.Fatalf("evidence = %+v", p.Evidence)
	}
	// The second prompt saw all three examples.
	if last := c.prompts[len(c.prompts)-1].User; !strings.Contains(last, "git push -u origin feat") || !strings.Contains(last, "git push origin fix") {
		t.Fatalf("rebuild prompt lacks combined evidence:\n%s", last)
	}
}

func TestLearnFailureAdvancesPosition(t *testing.T) {
	for name, c := range map[string]*recordingCaller{
		"call error":       {err: errors.New("timeout")},
		"broken JSON":      {answer: `{"allow":`},
		"unknown field":    {answer: `{"allow":[],"ask":[],"notes":"","summary":"","extra":1}`},
		"old allow format": {answer: `{"allow":["x"],"ask":[],"notes":"","summary":""}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := learnDir(t)
			writeEvents(t, d, pushRequests()...)
			res, err := newLearner(d, c).Run(context.Background())
			if err != nil || len(res.Errors) != 1 {
				t.Fatalf("%+v %v", res, err)
			}
			if pos, _ := Position(d); pos != "E2" {
				t.Fatalf("position = %q, want E2", pos)
			}
			if p, _ := LoadProposal(d.Root, "git push"); p != nil {
				t.Fatalf("proposal written: %+v", p)
			}
		})
	}
}

func TestLearnKeepsCurrentCardExamples(t *testing.T) {
	d := learnDir(t)
	cur, _ := card.Parse([]byte("key: git push\nallow: [Push a branch]\nexamples:\n  - { cmd: git push origin old, decision: ask, reason: old, by: user, at: 2026-11-01 }\n"))
	if err := (&card.Store{Root: d.Root}).Update(cur.Key, func(*card.Card) (*card.Card, error) { return cur, nil }); err != nil {
		t.Fatal(err)
	}
	r := bashReq("R1", "git push origin feat", "record", "git push")
	writeEvents(t, d, r, outcomeEv("E1", "R1", "user_allowed", ""))
	c := &recordingCaller{answer: proposeAnswer}
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ := LoadProposal(d.Root, "git push")
	if len(p.Card.Examples) != 2 || p.Card.Examples[0].Reason != "old" || p.Card.Examples[1].Cmd != "git push origin feat" {
		t.Fatalf("examples = %+v", p.Card.Examples)
	}
	// The card itself is untouched until review.
	if c2, _ := (&card.Store{Root: d.Root}).Load("git push"); len(c2.Examples) != 1 || c2.Allow[0] != "Push a branch" {
		t.Fatalf("card changed: %+v", c2)
	}
}

func TestRejectedEvidenceIsNotProposedAgain(t *testing.T) {
	d := learnDir(t)
	writeEvents(t, d, pushRequests()...)
	c := &recordingCaller{answer: proposeAnswer}
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ := LoadProposal(d.Root, "git push")
	if err := Reject(d, p); err != nil {
		t.Fatal(err)
	}
	if p, _ := LoadProposal(d.Root, "git push"); p != nil {
		t.Fatal("rejected proposal kept")
	}
	// Even if the same events are collected again (here by resetting the
	// position), they do not come back.
	if err := d.UpdateState(func(s *store.State) error { s.LearnPosition = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p, _ := LoadProposal(d.Root, "git push"); p != nil {
		t.Fatalf("rejected evidence proposed again: %+v", p)
	}
	if len(c.prompts) != 1 {
		t.Fatalf("%d learning calls, want 1", len(c.prompts))
	}
	// A new example for the key is proposed on its own.
	r3 := bashReq("R3", "git push origin fix", "no_card:git push", "git push")
	r3.MissingCards = []string{"git push"}
	writeEvents(t, d, r3, outcomeEv("E3", "R3", "user_allowed", ""))
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ = LoadProposal(d.Root, "git push")
	if p == nil || len(p.Evidence) != 1 || p.Evidence[0].EventID != "E3" {
		t.Fatalf("proposal = %+v", p)
	}
}

// The claude backend rewrites this sentence of the prompt; it must exist.
func TestSystemPromptNamesTheTool(t *testing.T) {
	if !strings.Contains(SystemPrompt, "by calling the "+ProposeTool+" tool once") {
		t.Fatal("SystemPrompt no longer says how to call the tool")
	}
}

func TestSaveProposalKeepsAnotherKeysProposal(t *testing.T) {
	root := t.TempDir()
	mine := &Proposal{Key: "git-lfs push", Summary: "s", Card: card.Card{Key: "git-lfs push", Allow: []string{"x"}}, CreatedAt: "2026-11-30"}
	if err := SaveProposal(root, mine); err != nil {
		t.Fatal(err)
	}
	other := &Proposal{Key: "git lfs-push", Summary: "s", Card: card.Card{Key: "git lfs-push", Allow: []string{"y"}}, CreatedAt: "2026-11-30"}
	if err := SaveProposal(root, other); err == nil || !strings.Contains(err.Error(), `holds the proposal of "git-lfs push"`) {
		t.Fatalf("SaveProposal over another key's proposal: %v", err)
	}
	if p, err := LoadProposal(root, "git-lfs push"); err != nil || p == nil || p.Card.Allow[0] != "x" {
		t.Fatalf("the other key's proposal is %+v (%v)", p, err)
	}
}

func TestRemoveProposalKeepsARegeneratedOne(t *testing.T) {
	root := t.TempDir()
	shown := &Proposal{Key: "git push", Summary: "s", Card: card.Card{Key: "git push", Allow: []string{"x"}}, Evidence: []Evidence{{EventID: "E1"}}, CreatedAt: "2026-11-30"}
	if err := SaveProposal(root, shown); err != nil {
		t.Fatal(err)
	}
	regenerated := *shown
	regenerated.Evidence = []Evidence{{EventID: "E1"}, {EventID: "E2"}}
	if err := SaveProposal(root, &regenerated); err != nil {
		t.Fatal(err)
	}
	if err := RemoveProposal(root, shown); err != nil {
		t.Fatal(err)
	}
	if p, err := LoadProposal(root, "git push"); err != nil || p == nil || len(p.Evidence) != 2 {
		t.Fatalf("the regenerated proposal is %+v (%v)", p, err)
	}
	if err := RemoveProposal(root, &regenerated); err != nil {
		t.Fatal(err)
	}
	if p, err := LoadProposal(root, "git push"); err != nil || p != nil {
		t.Fatalf("the reviewed proposal is still there: %+v (%v)", p, err)
	}
	if err := RemoveProposal(root, &regenerated); err != nil {
		t.Fatalf("removing a missing proposal: %v", err)
	}
}

func TestLearnDoesNotRepeatAnExampleTheCardHas(t *testing.T) {
	d := learnDir(t)
	// The denial with a reason added its ask example to the card when it
	// happened.
	cur, _ := card.Parse([]byte("key: git push\nallow: [Push a branch]\nexamples:\n  - { cmd: git push --force origin feat, decision: ask, reason: no force pushes, by: user, at: 2026-11-29 }\n"))
	if err := (&card.Store{Root: d.Root}).Update(cur.Key, func(*card.Card) (*card.Card, error) { return cur, nil }); err != nil {
		t.Fatal(err)
	}
	writeEvents(t, d, pushRequests()...)
	if _, err := newLearner(d, &recordingCaller{answer: proposeAnswer}).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, _ := LoadProposal(d.Root, "git push")
	n := 0
	for _, e := range p.Card.Examples {
		if e.Cmd == "git push --force origin feat" {
			n++
		}
	}
	if n != 1 || len(p.Card.Examples) != 2 {
		t.Fatalf("examples = %+v", p.Card.Examples)
	}
}

// keyCaller fails the prompts that mention failKey and counts the calls per
// key.
type keyCaller struct {
	failKey string
	calls   map[string]int
}

func (c *keyCaller) Call(_ context.Context, p backend.Prompt) (json.RawMessage, error) {
	for _, k := range []string{"git push", "make build"} {
		if strings.Contains(p.User, k) {
			c.calls[k]++
			if k == c.failKey {
				return nil, errors.New("timeout")
			}
		}
	}
	return json.RawMessage(proposeAnswer), nil
}

func TestLearnFailedKeyDoesNotRepeatOthers(t *testing.T) {
	d := learnDir(t)
	push := bashReq("R1", "git push origin feat", "record", "git push")
	build := bashReq("R2", "make build", "record", "make build")
	writeEvents(t, d, push, build, outcomeEv("E1", "R1", "user_allowed", ""), outcomeEv("E2", "R2", "user_allowed", ""))
	c := &keyCaller{failKey: "make build", calls: map[string]int{}}
	for range 2 {
		if _, err := newLearner(d, c).Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		p, err := LoadProposal(d.Root, "git push")
		if err != nil {
			t.Fatal(err)
		}
		if p != nil {
			if err := RemoveProposal(d.Root, p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if c.calls["git push"] != 1 || c.calls["make build"] != 1 {
		t.Fatalf("calls = %v, want one per key", c.calls)
	}
}

func TestBuildPromptGroupsAndBoundsEvidence(t *testing.T) {
	var evidence []Example
	for range 5000 {
		evidence = append(evidence, Example{Cmd: "go test ./...", Decision: "allow", By: "user"})
	}
	evidence = append(evidence, Example{Cmd: "go test ./...", Decision: "ask", Reason: "not now", By: "user"})
	for i := range 60 {
		evidence = append(evidence, Example{Cmd: fmt.Sprintf("go test ./pkg%d", i), Decision: "allow", By: "user"})
	}
	evidence = append(evidence, Example{Cmd: "go test -run X", Decision: "ask", By: "flag"})
	p, members, err := BuildPrompt("go test", nil, evidence, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != MaxPromptExamples {
		t.Fatalf("%d new examples, want %d", len(members), MaxPromptExamples)
	}
	if len(members[0]) != 5000 || members[1][0] != 5001 || members[len(members)-1][0] != len(evidence) {
		t.Fatalf("members = %v … %v", members[:2], members[len(members)-1])
	}
	for _, s := range []string{`"count": 5000`, `"reason": "not now"`, `"flagged": true`} {
		if !strings.Contains(p.User, s) {
			t.Errorf("prompt lacks %s", s)
		}
	}
	if len(p.User) > 20000 {
		t.Fatalf("prompt is %d bytes", len(p.User))
	}
}

func TestLearnPostCheckReadsEveryGroupedExample(t *testing.T) {
	d := learnDir(t)
	r1 := bashReq("R1", "git push origin feat", "record", "git push")
	r2 := bashReq("R2", "git push origin feat", "record", "git push")
	writeEvents(t, d, r1, r2, outcomeEv("E1", "R1", "user_allowed", ""), outcomeEv("E2", "R2", "user_allowed", ""))
	c := &recordingCaller{answer: `{"allow":[{"rule":"Push a feature branch","based_on":[1]}],"ask":[],"notes":"","summary":"s"}`}
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.prompts[0].User, `"count": 2`) {
		t.Fatalf("prompt:\n%s", c.prompts[0].User)
	}
	p, _ := LoadProposal(d.Root, "git push")
	if len(p.Evidence) != 2 || len(p.Card.Allow) != 1 || len(p.Dropped) != 0 {
		t.Fatalf("proposal = %+v", p)
	}
}

// progressLog records the Progress calls of a run as lines.
type progressLog struct{ lines []string }

func (p *progressLog) Begin(keys, examples int) {
	p.lines = append(p.lines, fmt.Sprintf("begin %d keys %d examples", keys, examples))
}

func (p *progressLog) KeyStart(n int, key string, examples int) {
	p.lines = append(p.lines, fmt.Sprintf("start %d %s %d", n, key, examples))
}

func (p *progressLog) KeyDone(key string, outcome KeyOutcome, took time.Duration) {
	p.lines = append(p.lines, fmt.Sprintf("done %s %d %s", key, outcome, took))
}

func TestLearnReportsProgressPerKey(t *testing.T) {
	d := learnDir(t)
	push := bashReq("R1", "git push origin feat", "record", "git push")
	build := bashReq("R2", "make build", "record", "make build")
	writeEvents(t, d, push, build, outcomeEv("E1", "R1", "user_allowed", ""), outcomeEv("E2", "R2", "user_allowed", ""))
	l := newLearner(d, &keyCaller{failKey: "make build", calls: map[string]int{}})
	clock := time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local)
	l.Now = func() time.Time { clock = clock.Add(time.Second); return clock }
	p := &progressLog{}
	l.Progress = p
	res, err := l.Run(context.Background())
	if err != nil || len(res.Proposed) != 1 || len(res.Errors) != 1 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	// Each key is announced before its model call, and the key that failed
	// is reported as failed. The clock ticks once more for the proposal's
	// date, so a written proposal takes two ticks.
	got := strings.Join(p.lines, "\n")
	want := strings.Join([]string{
		"begin 2 keys 2 examples",
		"start 1 git push 1",
		fmt.Sprintf("done git push %d 2s", KeyProposed),
		"start 2 make build 1",
		fmt.Sprintf("done make build %d 1s", KeyFailed),
	}, "\n")
	if got != want {
		t.Fatalf("progress:\n%s\nwant:\n%s", got, want)
	}
}

func TestLearnReportsNoChangeAndNothingToLearn(t *testing.T) {
	d := learnDir(t)
	writeEvents(t, d, pushRequests()...)
	c := &recordingCaller{answer: proposeAnswer}
	if _, err := newLearner(d, c).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	prop, _ := LoadProposal(d.Root, "git push")
	if err := Reject(d, prop); err != nil {
		t.Fatal(err)
	}
	// The same events again, all rejected: the key is learned without a
	// model call and nothing is written or counted as proposed.
	if err := d.UpdateState(func(s *store.State) error { s.LearnPosition = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	l := newLearner(d, c)
	p := &progressLog{}
	l.Progress = p
	res, err := l.Run(context.Background())
	if err != nil || len(res.Proposed) != 0 || len(res.Errors) != 0 || len(c.prompts) != 1 {
		t.Fatalf("result = %+v, %v, %d calls", res, err, len(c.prompts))
	}
	if got := strings.Join(p.lines, "|"); got != fmt.Sprintf("begin 1 keys 2 examples|start 1 git push 2|done git push %d 0s", KeyNoChange) {
		t.Fatalf("progress = %q", got)
	}
	// With nothing after the position, Progress hears nothing.
	p = &progressLog{}
	l.Progress = p
	if _, err := l.Run(context.Background()); err != nil || len(p.lines) != 0 {
		t.Fatalf("progress = %q, %v", p.lines, err)
	}
}
