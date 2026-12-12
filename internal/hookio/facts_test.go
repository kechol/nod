package hookio

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// judgeFacts returns the facts the judge would receive for in.
func judgeFacts(a *App, in *PermissionRequest) []store.Fact {
	proj := FindProject(in.Cwd)
	v := a.decide(in, proj)
	if v.reason == ReasonJudge {
		a.addFacts(&v, in, proj)
	}
	return v.facts
}

// TestEvaluateFactsOnlyWithTheJudge checks that nod explain without --judge
// computes no facts, which may run git (D-084).
func TestEvaluateFactsOnlyWithTheJudge(t *testing.T) {
	a := newApp(t)
	a.Config.Mode = config.ModeShadow
	saveCard(t, a, "key: cat\nallow:\n  - Read files\n")
	ti, _ := json.Marshal(map[string]string{"command": "cat /etc/hosts"})
	in := &PermissionRequest{Common: Common{SessionID: "s1", Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: ti}
	if ev := a.Evaluate(context.Background(), in, false); ev.Reason != ReasonJudge || len(ev.Facts) != 0 {
		t.Fatalf("without the judge: reason %q, facts %+v", ev.Reason, ev.Facts)
	}
	if ev := a.Evaluate(context.Background(), in, true); len(ev.Facts) == 0 {
		t.Fatal("with the judge: no facts")
	}
}

// TestFactsOnlyOnTheJudgePath checks that a request event carries facts when
// the call goes to the judge, and none in record mode or when a hard rule
// stops it.
func TestFactsOnlyOnTheJudgePath(t *testing.T) {
	for _, c := range []struct {
		mode, cmd string
		want      bool
	}{
		{config.ModeShadow, "cat /etc/hosts", true},
		{config.ModeRecord, "cat /etc/hosts", false},
		{config.ModeShadow, "cat ~/.ssh/config", false},
	} {
		a := newApp(t)
		a.Home = t.TempDir()
		a.Config.Mode = c.mode
		saveCard(t, a, "key: cat\nallow:\n  - Read files\n")
		ti, _ := json.Marshal(map[string]string{"command": c.cmd})
		in := &PermissionRequest{Common: Common{SessionID: "s1", Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: ti}
		if _, err := a.PermissionRequest(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		ev, err := a.Dir.LoadEvents()
		if err != nil || len(ev.Requests) != 1 {
			t.Fatalf("events = %+v, %v", ev, err)
		}
		facts := ev.Requests[0].Facts
		if got := len(facts) > 0; got != c.want {
			t.Errorf("%s %q: facts %+v, want any: %v", c.mode, c.cmd, facts, c.want)
		}
		if c.want && (facts[0] != store.Fact{Unit: 0, Kind: store.FactZone, Value: "/etc/hosts", Detail: "system"}) {
			t.Errorf("facts = %+v", facts)
		}
	}
}

// TestUnfamiliarFacts checks the new_option and new_env facts against the
// card's allow examples by the user and the requests the user allowed
// before, leaving out requests the judge allowed and outcomes that were not
// user allows (D-086).
func TestUnfamiliarFacts(t *testing.T) {
	a := newApp(t)
	a.Config.Mode = config.ModeShadow
	saveCard(t, a, `key: git push
allow:
  - Push feature branches
examples:
  - cmd: git push -u origin feat/a
    decision: allow
    by: user
    at: "2026-12-01"
  - cmd: git push --force origin feat/a
    decision: ask
    by: user
    at: "2026-12-01"
`)
	cwd := t.TempDir()
	record := func(id, cmd, outcome string, judgeAllowed bool) {
		t.Helper()
		units, err := shell.Parse(cmd, cwd)
		if err != nil {
			t.Fatal(err)
		}
		r := &store.Request{Type: store.TypeRequest, ID: id, ToolName: "Bash", Units: units}
		if judgeAllowed {
			r.Judge = &store.JudgeRecord{Allowed: true}
		}
		if err := a.Dir.AppendEvent(denyNow, r); err != nil {
			t.Fatal(err)
		}
		if err := a.Dir.AppendEvent(denyNow, &store.Outcome{Type: store.TypeOutcome, ID: "o" + id, RequestID: id, Outcome: outcome}); err != nil {
			t.Fatal(err)
		}
	}
	record("r1", "GIT_TRACE=1 git push --dry-run origin feat/b", store.OutcomeUserAllowed, false)
	record("r2", "git push --no-verify origin feat/c", store.OutcomeUserAllowed, true)
	record("r3", "git push --tags origin", store.OutcomeUserDenied, false)

	cmd := "GIT_TRACE=1 LANG=C git push -u --dry-run --no-verify --tags --force origin feat/a"
	ti, _ := json.Marshal(map[string]string{"command": cmd})
	in := &PermissionRequest{Common: Common{SessionID: "s1", Cwd: cwd, PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: ti}
	var got []string
	for _, f := range judgeFacts(a, in) {
		if f.Kind == store.FactNewOption || f.Kind == store.FactNewEnv {
			got = append(got, f.Kind+":"+f.Value)
		}
	}
	want := "new_option:--no-verify new_option:--tags new_option:--force new_env:LANG"
	if s := strings.Join(got, " "); s != want {
		t.Errorf("facts %q, want %q", s, want)
	}
}
