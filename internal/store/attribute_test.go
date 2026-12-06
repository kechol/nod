package store

import (
	"strings"
	"testing"

	"github.com/kechol/nod/internal/shell"
)

func units(keys ...string) []shell.Unit {
	var us []shell.Unit
	for _, k := range keys {
		us = append(us, shell.Unit{Key: k})
	}
	return us
}

func TestAttributedKeys(t *testing.T) {
	cases := []struct {
		name string
		req  Request
		want string
	}{
		{
			name: "rule 1: the keys without a card",
			req: Request{Reason: "no_card:make lint", Units: units("cd", "make lint", "git push", "go vet"),
				MissingCards: []string{"make lint", "go vet"}},
			want: "make lint,go vet",
		},
		{
			name: "rule 1 wins over a judge record",
			req: Request{Reason: "no_card:x", Units: units("x", "y"), MissingCards: []string{"x"},
				Judge: &JudgeRecord{Units: []JudgeUnit{{Key: "y", Decision: "ask"}}}},
			want: "x",
		},
		{
			name: "rule 2: the keys the judge asked on",
			req: Request{Reason: "judge_ask", Units: units("make test", "git push", "tee"),
				Judge: &JudgeRecord{Units: []JudgeUnit{{Key: "make test", Decision: "allow"}, {Key: "git push", Decision: "ask"}, {Key: "tee", Decision: "ask"}}}},
			want: "git push,tee",
		},
		{
			name: "rule 3: all cards present in record mode",
			req:  Request{Reason: "record", Units: units("cd", "make test", "echo", "git push")},
			want: "make test,git push",
		},
		{
			name: "rule 3: a flag on an automatic allow",
			req: Request{Decision: "allow", Reason: "judge_allow", Units: units("git push", "make test"),
				Judge: &JudgeRecord{Allowed: true, Units: []JudgeUnit{{Key: "git push", Decision: "allow"}, {Key: "make test", Decision: "allow"}}}},
			want: "git push,make test",
		},
		{
			name: "rule 3: a judge error has no asked units",
			req:  Request{Reason: "judge_error", Units: units("git push"), Judge: &JudgeRecord{Error: "timeout"}},
			want: "git push",
		},
		{
			name: "repeated keys appear once",
			req:  Request{Reason: "record", Units: units("make", "make", "git push", "make")},
			want: "make,git push",
		},
		{
			name: "card_ask attributes to the non-trivial keys",
			req:  Request{Reason: "card_ask:rm", Units: units("rm", "ls")},
			want: "rm,ls",
		},
		{
			name: "trivial only",
			req:  Request{Reason: "trivial", Units: units("cd", "echo")},
			want: "",
		},
		{
			name: "no units",
			req:  Request{Reason: "unsupported_syntax"},
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Join(c.req.AttributedKeys(), ","); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestHardRuleRequestsAreNotAttributed(t *testing.T) {
	for _, reason := range []string{"hard:privilege", "hard:write-outside", "hard:no-npm-publish"} {
		r := &Request{Reason: reason, Units: units("sudo", "git push"), MissingCards: []string{"sudo", "git push"}}
		if got := r.AttributedKeys(); got != nil {
			t.Errorf("%s: attributed to %v", reason, got)
		}
	}
}
