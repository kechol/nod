package learn

import (
	"strings"
	"testing"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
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
		req  store.Request
		want string
	}{
		{
			name: "rule 1: the keys without a card",
			req: store.Request{Reason: "no_card:make lint", Units: units("cd", "make lint", "git push", "go vet"),
				MissingCards: []string{"make lint", "go vet"}},
			want: "make lint,go vet",
		},
		{
			name: "rule 1 wins over a judge record",
			req: store.Request{Reason: "no_card:x", Units: units("x", "y"), MissingCards: []string{"x"},
				Judge: &store.JudgeRecord{Units: []store.JudgeUnit{{Key: "y", Decision: "ask"}}}},
			want: "x",
		},
		{
			name: "rule 2: the keys the judge asked on",
			req: store.Request{Reason: "judge_ask", Units: units("make test", "git push", "tee"),
				Judge: &store.JudgeRecord{Units: []store.JudgeUnit{{Key: "make test", Decision: "allow"}, {Key: "git push", Decision: "ask"}, {Key: "tee", Decision: "ask"}}}},
			want: "git push,tee",
		},
		{
			name: "rule 3: all cards present in record mode",
			req:  store.Request{Reason: "record", Units: units("cd", "make test", "echo", "git push")},
			want: "make test,git push",
		},
		{
			name: "rule 3: a flag on an automatic allow",
			req: store.Request{Decision: "allow", Reason: "judge_allow", Units: units("git push", "make test"),
				Judge: &store.JudgeRecord{Allowed: true, Units: []store.JudgeUnit{{Key: "git push", Decision: "allow"}, {Key: "make test", Decision: "allow"}}}},
			want: "git push,make test",
		},
		{
			name: "rule 3: a judge error has no asked units",
			req:  store.Request{Reason: "judge_error", Units: units("git push"), Judge: &store.JudgeRecord{Error: "timeout"}},
			want: "git push",
		},
		{
			name: "repeated keys appear once",
			req:  store.Request{Reason: "record", Units: units("make", "make", "git push", "make")},
			want: "make,git push",
		},
		{
			name: "card_ask attributes to the non-trivial keys",
			req:  store.Request{Reason: "card_ask:rm", Units: units("rm", "ls")},
			want: "rm,ls",
		},
		{
			name: "trivial only",
			req:  store.Request{Reason: "trivial", Units: units("cd", "echo")},
			want: "",
		},
		{
			name: "no units",
			req:  store.Request{Reason: "unsupported_syntax"},
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Join(AttributedKeys(&c.req), ","); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestHardRuleRequestsAreNotAttributed(t *testing.T) {
	for _, reason := range []string{"hard:privilege", "hard:write-outside", "hard:no-npm-publish"} {
		r := &store.Request{Reason: reason, Units: units("sudo", "git push"), MissingCards: []string{"sudo", "git push"}}
		if got := AttributedKeys(r); got != nil {
			t.Errorf("%s: attributed to %v", reason, got)
		}
	}
	// A configured deny answered in enforce mode is also a hard rule.
	r := &store.Request{Decision: "deny", Reason: "hard:no-npm-publish", Units: units("npm publish")}
	if got := AttributedKeys(r); got != nil {
		t.Errorf("deny: attributed to %v", got)
	}
}
