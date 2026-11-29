package stats

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

func req(id, ts, mode, decision, reason, command string, keys ...string) *store.Request {
	ti, _ := json.Marshal(map[string]string{"command": command})
	r := &store.Request{Type: "request", ID: id, TS: ts, PermissionMode: mode, ToolName: "Bash", ToolInput: ti, Cwd: "/w", Decision: decision, Reason: reason}
	for _, k := range keys {
		r.Units = append(r.Units, shell.Unit{Key: k})
	}
	return r
}

func outcome(rid, o string) *store.Outcome {
	return &store.Outcome{Type: "outcome", RequestID: rid, Outcome: o}
}

func fixture() *store.Events {
	evs := &store.Events{Outcomes: map[string]*store.Outcome{}}
	evs.Requests = []*store.Request{
		// An old request recorded with the provisional first-word key.
		req("R1", "2026-11-20T10:00:00.000Z", "default", "fallthrough", "record", "git push origin feat", "git"),
		req("R2", "2026-11-25T10:00:00.000Z", "default", "fallthrough", "no_card:git push", "git push -u origin x", "git push"),
		req("R3", "2026-11-26T10:00:00.000Z", "acceptEdits", "fallthrough", "no_card:make test", "make test && git push", "make test", "git push"),
		req("R4", "2026-11-27T10:00:00.000Z", "default", "fallthrough", "hard:privilege", "sudo ls", "sudo"),
		req("R5", "2026-11-28T10:00:00.000Z", "default", "fallthrough", "unsupported_syntax", "for f in *; do :; done"),
		req("R6", "2026-11-29T10:00:00.000Z", "auto", "fallthrough", "trivial", "cd x && echo hi", "cd", "echo"),
		req("R7", "2026-11-29T11:00:00.000Z", "default", "deny", "hard:no-npm-publish", "npm publish", "npm publish"),
	}
	for _, o := range []*store.Outcome{
		outcome("R1", "user_allowed"), outcome("R2", "user_allowed"), outcome("R3", "user_denied"),
		outcome("R4", "unknown"), outcome("R6", "user_allowed"),
	} {
		evs.Outcomes[o.RequestID] = o
	}
	return evs
}

func renorm(r *store.Request) []shell.Unit {
	call, err := normalize.Normalize(r.ToolName, r.ToolInput, r.Cwd, nil)
	if err != nil {
		return nil
	}
	return call.Units
}

func keyCounts(rep *Report, key string) *KeyCounts {
	for i := range rep.Keys {
		if rep.Keys[i].Key == key {
			return &rep.Keys[i]
		}
	}
	return nil
}

func TestComputeAllTime(t *testing.T) {
	rep := Compute(fixture(), time.Time{}, renorm)
	want := Counts{Requests: 7, Deny: 1, Fallthrough: 6, UserAllowed: 3, UserDenied: 1, Unknown: 1, Pending: 2}
	if rep.Total != want {
		t.Fatalf("total = %+v, want %+v", rep.Total, want)
	}
	wantReasons := map[string]int{"record": 1, "no_card": 2, "hard:privilege": 1, "unsupported_syntax": 1, "trivial": 1}
	if len(rep.Reasons) != len(wantReasons) {
		t.Fatalf("reasons = %v", rep.Reasons)
	}
	for k, v := range wantReasons {
		if rep.Reasons[k] != v {
			t.Errorf("reason %s = %d, want %d", k, rep.Reasons[k], v)
		}
	}
	wantModes := map[string]int{"default": 5, "acceptEdits": 1, "auto": 1}
	for k, v := range wantModes {
		if rep.ByPermissionMode[k] != v {
			t.Errorf("mode %s = %d, want %d", k, rep.ByPermissionMode[k], v)
		}
	}
	// R1 is re-normalized from "git" to "git push".
	gp := keyCounts(rep, "git push")
	if gp == nil || gp.Requests != 3 || gp.UserAllowed != 2 || gp.UserDenied != 1 || gp.Reasons["no_card"] != 2 || gp.Reasons["record"] != 1 {
		t.Fatalf("git push = %+v", gp)
	}
	if keyCounts(rep, "git") != nil {
		t.Fatal("provisional key survived re-normalization")
	}
	if mk := keyCounts(rep, "make test"); mk == nil || mk.Requests != 1 || mk.UserDenied != 1 {
		t.Fatalf("make test = %+v", mk)
	}
	if nk := keyCounts(rep, NoKey); nk == nil || nk.Requests != 2 || nk.Pending != 1 || nk.UserAllowed != 1 {
		t.Fatalf("no key = %+v", nk)
	}
	if np := keyCounts(rep, "npm publish"); np == nil || np.Deny != 1 || np.Pending != 1 {
		t.Fatalf("npm publish = %+v", np)
	}
	if rep.Keys[0].Key != "git push" {
		t.Fatalf("order = %+v", rep.Keys)
	}
}

func TestComputeSince(t *testing.T) {
	since := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	rep := Compute(fixture(), since, renorm)
	if rep.Total.Requests != 4 || rep.Total.UserAllowed != 1 || rep.Total.Unknown != 1 || rep.Total.Pending != 2 {
		t.Fatalf("total = %+v", rep.Total)
	}
	if keyCounts(rep, "git push") != nil {
		t.Fatal("old requests counted")
	}
}

func TestComputeWithoutRenormalize(t *testing.T) {
	rep := Compute(fixture(), time.Time{}, nil)
	if g := keyCounts(rep, "git"); g == nil || g.Requests != 1 {
		t.Fatalf("git = %+v", g)
	}
}

func TestParseSince(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"7d":                   now.Add(-7 * 24 * time.Hour),
		"12h":                  now.Add(-12 * time.Hour),
		"30m":                  now.Add(-30 * time.Minute),
		"2w":                   now.Add(-14 * 24 * time.Hour),
		"2026-11-01T00:00:00Z": time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		"":                     {},
	}
	for in, want := range cases {
		got, ok := ParseSince(in, now)
		if !ok || !got.Equal(want) {
			t.Errorf("ParseSince(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	if got, ok := ParseSince("2026-11-01", now); !ok || got.Format("2006-01-02") != "2026-11-01" {
		t.Errorf("date: %v %v", got, ok)
	}
	for _, bad := range []string{"7", "d", "0d", "-1d", "7y", "abc", "1.5d"} {
		if _, ok := ParseSince(bad, now); ok {
			t.Errorf("ParseSince(%q) accepted", bad)
		}
	}
}

func TestReasonClass(t *testing.T) {
	cases := map[string]string{"no_card:git push": "no_card", "card_ask:x": "card_ask", "hard:privilege": "hard:privilege", "record": "record"}
	for in, want := range cases {
		if got := ReasonClass(in); got != want {
			t.Errorf("ReasonClass(%q) = %q", in, got)
		}
	}
}
