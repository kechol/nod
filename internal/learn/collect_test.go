package learn

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

func bashReq(id, command, reason string, keys ...string) *store.Request {
	ti, _ := json.Marshal(map[string]string{"command": command})
	r := &store.Request{Type: "request", ID: id, TS: "2026-11-28T10:00:00.000Z", ToolName: "Bash", ToolInput: ti, Cwd: "/w", Decision: "fallthrough", Reason: reason}
	for _, k := range keys {
		r.Units = append(r.Units, shell.Unit{Key: k})
	}
	return r
}

func outcomeEv(id, rid, o, reason string) *store.Outcome {
	ev := &store.Outcome{Type: "outcome", ID: id, RequestID: rid, TS: "2026-11-29T10:00:00.000Z", Outcome: o}
	if reason != "" {
		ev.DenyReason = &reason
	}
	return ev
}

func events(reqs []*store.Request, outs []*store.Outcome, flags []*store.Flag) *store.Events {
	evs := &store.Events{Requests: reqs, Outcomes: map[string]*store.Outcome{}, Flags: flags}
	for _, o := range outs {
		evs.Outcomes[o.RequestID] = o
		evs.OutcomeList = append(evs.OutcomeList, o)
	}
	return evs
}

func fixture() *store.Events {
	shadow := bashReq("R3", "git push origin feat", "shadow_allow", "git push")
	shadow.Judge = &store.JudgeRecord{Allowed: true}
	judgeAsk := bashReq("R4", "git push --force", "judge_ask", "git push")
	judgeAsk.Judge = &store.JudgeRecord{Units: []store.JudgeUnit{{Key: "git push", Decision: "ask"}}}
	ctx := bashReq("R1", "git push -u origin feat", "no_card:git push", "git push")
	ctx.MissingCards = []string{"git push"}
	ctx.UserContext = []string{"fix it", "push so I can open a PR"}
	return events(
		[]*store.Request{
			ctx,
			bashReq("R2", "make test && git push", "record", "make test", "git push"),
			shadow,
			judgeAsk,
			bashReq("R5", "sudo make install", "hard:privilege", "sudo"),
			bashReq("R6", "make lint", "no_card:make lint", "make lint"),
		},
		[]*store.Outcome{
			outcomeEv("E01", "R1", "user_allowed", ""),
			outcomeEv("E02", "R2", "user_denied", "not before review"),
			outcomeEv("E03", "R3", "user_allowed", ""), // judge already allowed: excluded
			outcomeEv("E04", "R4", "user_denied", ""),  // denial without reason still counts
			outcomeEv("E05", "R5", "user_allowed", ""), // hard rule: excluded
			outcomeEv("E06", "R6", "unknown", ""),      // unknown: excluded
			outcomeEv("E07", "R404", "user_allowed", ""),
		},
		[]*store.Flag{{Type: "flag", ID: "E08", RequestID: "R3", TS: "2026-11-30T09:00:00.000Z", Note: "feat is shared"}},
	)
}

func TestCollectGroupsByKey(t *testing.T) {
	batches, last := Collect(fixture(), "")
	if last != "E08" {
		t.Fatalf("last = %q", last)
	}
	if len(batches) != 2 || batches[0].Key != "git push" || batches[1].Key != "make test" {
		t.Fatalf("batches = %+v", batches)
	}
	gp := batches[0]
	if gp.Allowed != 1 || gp.Denied != 3 || len(gp.Examples) != 4 {
		t.Fatalf("git push = %+v", gp)
	}
	ids := ""
	for _, e := range gp.Examples {
		ids += e.EventID + " "
	}
	if ids != "E01 E02 E04 E08 " {
		t.Fatalf("git push events = %q", ids)
	}
	first := gp.Examples[0]
	if first.Decision != "allow" || first.Cmd != "git push -u origin feat" || first.Context != "push so I can open a PR" || first.By != "user" {
		t.Fatalf("first = %+v", first)
	}
	if e := gp.Examples[1]; e.Decision != "ask" || e.Reason != "not before review" || e.Cmd != "make test && git push" {
		t.Fatalf("denial = %+v", e)
	}
	if e := gp.Examples[3]; e.By != "flag" || e.Decision != "ask" || e.Reason != "feat is shared" || e.RequestID != "R3" {
		t.Fatalf("flag = %+v", e)
	}
	if mt := batches[1]; mt.Denied != 1 || mt.Allowed != 0 || mt.Examples[0].EventID != "E02" {
		t.Fatalf("make test = %+v", mt)
	}
}

func TestCollectExcludes(t *testing.T) {
	batches, _ := Collect(fixture(), "")
	for _, b := range batches {
		for _, e := range b.Examples {
			switch e.EventID {
			case "E03", "E05", "E06", "E07":
				t.Errorf("%s: excluded event %s collected", b.Key, e.EventID)
			}
		}
		if b.Key == "sudo" || b.Key == "make lint" {
			t.Errorf("batch for %s", b.Key)
		}
	}
}

func TestCollectNeverTwice(t *testing.T) {
	d, err := store.Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	evs := fixture()
	pos, _ := Position(d)
	batches, last := Collect(evs, pos)
	if len(batches) == 0 {
		t.Fatal("nothing collected")
	}
	if err := Advance(d, last); err != nil {
		t.Fatal(err)
	}
	pos, _ = Position(d)
	if pos != "E08" {
		t.Fatalf("position = %q", pos)
	}
	again, last2 := Collect(evs, pos)
	if len(again) != 0 || last2 != "E08" {
		t.Fatalf("collected again: %+v (last %q)", again, last2)
	}
	// A new event after the position is collected alone.
	evs.OutcomeList = append(evs.OutcomeList, outcomeEv("E09", "R6", "user_allowed", ""))
	next, _ := Collect(evs, pos)
	if len(next) != 1 || next[0].Key != "make lint" || len(next[0].Examples) != 1 || next[0].Examples[0].EventID != "E09" {
		t.Fatalf("next = %+v", next)
	}
	// The position never moves back.
	if err := Advance(d, "E01"); err != nil {
		t.Fatal(err)
	}
	if pos, _ := Position(d); pos != "E08" {
		t.Fatalf("position moved back to %q", pos)
	}
}

func TestCollectWithRealIDs(t *testing.T) {
	base := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	r := bashReq(store.NewID(base), "make", "record", "make")
	o1 := outcomeEv(store.NewID(base.Add(time.Second)), r.ID, "user_allowed", "")
	evs := events([]*store.Request{r}, []*store.Outcome{o1}, nil)
	_, last := Collect(evs, "")
	o2 := outcomeEv(store.NewID(base.Add(2*time.Second)), r.ID, "user_denied", "no")
	evs = events([]*store.Request{r}, []*store.Outcome{o1, o2}, nil)
	b, _ := Collect(evs, last)
	if len(b) != 1 || len(b[0].Examples) != 1 || b[0].Examples[0].Decision != "ask" {
		t.Fatalf("%+v", b)
	}
}

func BenchmarkCollect(b *testing.B) {
	var reqs []*store.Request
	var outs []*store.Outcome
	for i := range 10000 {
		id := fmt.Sprintf("R%05d", i)
		reqs = append(reqs, bashReq(id, "go test ./...", "record", "go test"))
		outs = append(outs, outcomeEv(fmt.Sprintf("E%05d", i), id, "user_allowed", ""))
	}
	evs := events(reqs, outs, nil)
	for b.Loop() {
		Collect(evs, "")
	}
}
