package review

import (
	"bufio"
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/store"
)

func TestDiff(t *testing.T) {
	cases := []struct {
		a, b, want string
	}{
		{"a,b,c", "a,b,c", "  a|  b|  c"},
		{"a,b,c", "a,x,c", "  a|- b|+ x|  c"},
		{"", "a,b", "+ a|+ b"},
		{"a,b", "", "- a|- b"},
		{"a,b,c,d", "a,c,d,e", "  a|- b|  c|  d|+ e"},
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ",")
	}
	for _, c := range cases {
		if got := strings.Join(Diff(split(c.a), split(c.b)), "|"); got != c.want {
			t.Errorf("Diff(%q, %q) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
}

func TestAutoAllowsKeepsTheNewest(t *testing.T) {
	evs := &store.Events{}
	for i := 1; i <= maxAllowsShown+5; i++ {
		evs.Requests = append(evs.Requests, &store.Request{ID: fmt.Sprintf("R%03d", i), Decision: store.DecisionAllow})
		evs.Requests = append(evs.Requests, &store.Request{ID: fmt.Sprintf("R%03dx", i), Decision: store.DecisionFallthrough})
	}
	allows, older := autoAllows(evs, "R002")
	if len(allows) != maxAllowsShown || older != 3 || allows[0].ID != "R006" || allows[len(allows)-1].ID != fmt.Sprintf("R%03d", maxAllowsShown+5) {
		t.Fatalf("got %d allows from %s, %d older", len(allows), allows[0].ID, older)
	}
	if allows, older := autoAllows(evs, fmt.Sprintf("R%03d", maxAllowsShown+5)); len(allows) != 0 || older != 0 {
		t.Fatalf("after the newest: %d, %d", len(allows), older)
	}
}

// An allow flagged by a review that stopped on an error is not listed again.
func TestAutoAllowsSkipsFlagged(t *testing.T) {
	evs := &store.Events{
		Requests: []*store.Request{{ID: "R1", Decision: store.DecisionAllow}, {ID: "R2", Decision: store.DecisionAllow}},
		Flags:    []*store.Flag{{RequestID: "R1"}},
	}
	if allows, _ := autoAllows(evs, ""); len(allows) != 1 || allows[0].ID != "R2" {
		t.Fatalf("allows = %+v", allows)
	}
}

func newSession(t *testing.T, input string) (*Session, *bytes.Buffer) {
	t.Helper()
	d, err := store.Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	return &Session{Dir: d, In: bufio.NewReader(strings.NewReader(input)), Out: &out}, &out
}

func evidence(id, cmd, decision, reason, by, context string) learn.Evidence {
	return learn.Evidence{EventID: id, Tool: "Bash", Cmd: cmd, Context: context, Decision: decision, Reason: reason, By: by, At: "2026-12-01"}
}

// Nine groups of evidence: the five shown are the asks and then the allows
// seen most often, and the card diff comes after them.
func TestShowCapsEvidence(t *testing.T) {
	p := &learn.Proposal{Key: "git push", Summary: "Learned", Card: card.Card{Key: "git push", Allow: []string{"Push a work branch"}, Ask: []string{}}, Counts: learn.Counts{Allowed: 15, Denied: 2}}
	n := 0
	add := func(cmd, decision, reason, by string, times int) {
		for range times {
			n++
			p.Evidence = append(p.Evidence, evidence(fmt.Sprintf("E%d", n), cmd, decision, reason, by, "context of "+cmd))
		}
	}
	add("git push origin a", "allow", "", "user", 1)
	add("git push origin b", "allow", "", "user", 4)
	add("git push --force origin a", "ask", "no force pushes", "user", 1)
	add("git push origin c", "allow", "", "user", 1)
	add("git push origin d", "allow", "", "user", 3)
	add("git push upstream main", "ask", "upstream is not ours", "flag", 1)
	add("git push origin e", "allow", "", "user", 1)
	add("git push origin f", "allow", "", "user", 2)
	add("git push origin g", "allow", "", "user", 2)

	s, out := newSession(t, "v\ns\n")
	if _, err := s.Run([]*learn.Proposal{p}); err != nil {
		t.Fatal(err)
	}
	first, all, _ := strings.Cut(out.String(), "[v]iew all evidence? ")
	want := "Evidence (15 allowed, 2 denied; 5 of 9 shown, v shows all):\n" +
		"  ask         git push --force origin a — no force pushes\n" +
		"  flag        git push upstream main — upstream is not ours\n" +
		"  allow   ×4  git push origin b\n" +
		"  allow   ×3  git push origin d\n" +
		"  allow   ×2  git push origin f\n" +
		"\nNew card:\n"
	if !strings.Contains(first, want) || strings.Contains(first, "context of") {
		t.Fatalf("first view:\n%s", first)
	}
	if strings.Index(first, "New card:") < strings.Index(first, "Evidence") {
		t.Fatalf("card diff before the evidence:\n%s", first)
	}
	// v lists every group with its context, then asks again.
	for _, w := range []string{"Evidence (15 allowed, 2 denied):\n", "  allow       git push origin e\n", "              context: context of git push origin e\n"} {
		if !strings.Contains(all, w) {
			t.Fatalf("all evidence lacks %q:\n%s", w, all)
		}
	}
	if strings.Count(all, "[v]iew all evidence? ") != 1 || !strings.Contains(all, "Kept for later.") {
		t.Fatalf("after v:\n%s", all)
	}
}

// The examples are summarized, and every example that applying the proposal
// pushes off the card is listed, as apply writes it.
func TestShowListsRemovedExamples(t *testing.T) {
	s, out := newSession(t, "")
	current := card.Card{Key: "make test", Allow: []string{"Run the tests"}, Ask: []string{}}
	for i := range card.MaxExamples {
		current.Examples = append(current.Examples, card.Example{Cmd: fmt.Sprintf("make test N=%d", i), Decision: "allow", By: "user", At: fmt.Sprintf("2026-11-%02d", i+10)})
	}
	if err := (&card.Store{Root: s.Dir.Root}).Update("make test", func(*card.Card) (*card.Card, error) { return &current, nil }); err != nil {
		t.Fatal(err)
	}
	p := &learn.Proposal{Key: "make test", Card: current, Counts: learn.Counts{Allowed: 2}}
	for i := range 2 {
		e := evidence(fmt.Sprintf("E%d", i), fmt.Sprintf("make test V=%d", i), "allow", "", "user", "")
		p.Evidence = append(p.Evidence, e)
		p.Card.AddExample(card.Example{Cmd: e.Cmd, Decision: e.Decision, By: e.By, At: "2026-12-01"}, card.MaxExamples)
	}
	s.show(1, 1, p)
	want := "  examples: 6 kept, 2 added, 2 removed\n" +
		"  - allow  make test N=0\n" +
		"  - allow  make test N=1\n"
	if !strings.Contains(out.String(), want) || strings.Contains(out.String(), "cmd:") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestEvidenceIsCutToTheWidth(t *testing.T) {
	s, out := newSession(t, "")
	s.Width = 30
	p := &learn.Proposal{Key: "echo", Card: card.Card{Key: "echo"}, Counts: learn.Counts{Allowed: 1},
		Evidence: []learn.Evidence{evidence("E1", "echo 日本語のとても長いメッセージを出力する", "allow", "", "user", "")}}
	s.show(1, 1, p)
	if !strings.Contains(out.String(), "  allow       echo 日本語のと…\n") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestCut(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"abcdef", 0, "abcdef"},
		{"abcdef", 6, "abcdef"},
		{"abcdef", 5, "abcd…"},
		{"ab日本語cd", 6, "ab日…"},
		{"ab日本語cd", 7, "ab日本…"},
	}
	for _, c := range cases {
		if got := Cut(c.in, c.width); got != c.want || columns(got) > max(c.width, columns(c.in)) {
			t.Errorf("Cut(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}

var sgr = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Colors wrap text that was escaped and cut first: recorded control
// characters stay escaped, and the codes take no width.
func TestColorAfterEscapingAndCutting(t *testing.T) {
	s, out := newSession(t, "")
	s.Color = true
	s.Width = 40
	s.Escape = func(t string) string { return strings.ReplaceAll(t, "\x1b", `\x1b`) }
	p := &learn.Proposal{Key: "echo", Card: card.Card{Key: "echo", Allow: []string{"Print text"}}, Counts: learn.Counts{Allowed: 1, Denied: 1},
		Evidence: []learn.Evidence{
			evidence("E1", "echo \x1b[2J hello there, this is a long line", "allow", "", "user", ""),
			evidence("E2", "echo secret", "ask", "no secrets", "user", ""),
		}}
	s.show(1, 1, p)
	got := out.String()
	for _, want := range []string{
		"\x1b[1mProposal 1/1: echo\x1b[0m\n",
		"  \x1b[31mask  \x1b[0m       echo secret — no secrets\n",
		"  \x1b[32mallow\x1b[0m       echo \\x1b[2J hello there,…\n",
		"\x1b[32m  + allow:\x1b[0m\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, l := range strings.Split(sgr.ReplaceAllString(got, ""), "\n") {
		if strings.Contains(l, "\x1b") {
			t.Errorf("raw escape in %q", l)
		}
		if strings.HasPrefix(l, "  allow") && columns(l) > s.Width {
			t.Errorf("%q is wider than %d", l, s.Width)
		}
	}
}
