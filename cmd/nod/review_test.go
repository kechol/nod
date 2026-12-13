package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/learn"
	"github.com/kechol/nod/internal/store"
)

func saveProposal(t *testing.T, dataDir, key, allow string, eventIDs ...string) {
	t.Helper()
	p := &learn.Proposal{
		Key:       key,
		Summary:   "Learned " + key,
		Card:      card.Card{Key: key, Allow: []string{allow}, Ask: []string{"Anything else"}},
		Counts:    learn.Counts{Allowed: len(eventIDs)},
		CreatedAt: "2026-11-30",
	}
	for _, id := range eventIDs {
		p.Evidence = append(p.Evidence, learn.Evidence{EventID: id, RequestID: "R-" + id, Tool: "Bash", Cmd: key + " --example", Decision: "allow", By: "user", At: "2026-11-29"})
		p.Card.Examples = append(p.Card.Examples, card.Example{Cmd: key + " --example", Decision: "allow", By: "user", At: "2026-11-29"})
	}
	if err := learn.SaveProposal(dataDir, p); err != nil {
		t.Fatal(err)
	}
}

func proposalExists(dataDir, key string) bool {
	_, err := os.Stat(learn.ProposalPath(dataDir, key))
	return err == nil
}

func TestReviewAllFourChoices(t *testing.T) {
	dataDir := isolateHome(t)
	saveProposal(t, dataDir, "git push", "Push a work branch", "E1")
	saveProposal(t, dataDir, "make test", "Run the tests", "E2")
	saveProposal(t, dataDir, "npm install", "Install dependencies", "E3")
	saveProposal(t, dataDir, "terraform plan", "Plan changes", "E4", "E5")
	// The existing git push card has an example added after the proposal.
	writeCard(t, dataDir, "git-push", "key: git push\nallow: [Old rule]\nexamples:\n  - { cmd: git push -f, decision: ask, reason: no force, by: user, at: 2026-11-30 }\n")
	fakeEditor(t, "key: make test\nallow:\n  - Run the unit tests only\nask: []\n")

	out, errOut, code := runCLI(t, "x\na\ne\ns\nr\n", "review", "--no-learn")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	cards := &card.Store{Root: dataDir}

	// a: the proposal replaced the rules and kept the newer example.
	gp, _ := cards.Load("git push")
	if gp == nil || strings.Join(gp.Allow, "|") != "Push a work branch" || len(gp.Examples) != 2 || gp.Examples[1].Reason != "no force" {
		t.Fatalf("git push card = %+v", gp)
	}
	if proposalExists(dataDir, "git push") {
		t.Fatal("approved proposal left behind")
	}
	// e: the edited card was applied.
	mt, _ := cards.Load("make test")
	if mt == nil || strings.Join(mt.Allow, "|") != "Run the unit tests only" {
		t.Fatalf("make test card = %+v", mt)
	}
	if proposalExists(dataDir, "make test") {
		t.Fatal("edited proposal left behind")
	}
	// s: kept, no card.
	if !proposalExists(dataDir, "npm install") {
		t.Fatal("skipped proposal removed")
	}
	if c, _ := cards.Load("npm install"); c != nil {
		t.Fatal("skipped proposal created a card")
	}
	// r: removed, remembered, no card.
	if proposalExists(dataDir, "terraform plan") {
		t.Fatal("rejected proposal left behind")
	}
	if c, _ := cards.Load("terraform plan"); c != nil {
		t.Fatal("rejected proposal created a card")
	}
	b, _ := os.ReadFile(filepath.Join(dataDir, "state.json"))
	var st store.State
	if err := json.Unmarshal(b, &st); err != nil || strings.Join(st.Rejected["terraform plan"], ",") != "E4,E5" {
		t.Fatalf("state = %s (%v)", b, err)
	}

	for _, want := range []string{
		"Proposal 1/4: git push",
		"Changes to the card:",
		"    key: git push",
		"+   - Push a work branch",
		"-   - Old rule",
		"New card:",
		"Evidence (1 allowed, 0 denied):",
		"  allow       git push --example\n",
		"  examples: 1 kept, 1 added\n",
		"Evidence (2 allowed, 0 denied):",
		"  allow   ×2  terraform plan --example\n",
		"Approved 1, edited 1, kept 1, rejected 1.",
	} {
		if !strings.Contains(out, strings.TrimSuffix(want, "\n")) {
			t.Errorf("output lacks %q", want)
		}
	}
	// The unknown answer "x" was asked again rather than taken.
	if strings.Count(out, "[a]pprove, [e]dit, [s]kip, [r]eject, [v]iew all evidence? ") != 5 {
		t.Errorf("prompts:\n%s", out)
	}
}

func TestReviewEndOfInputKeepsTheRest(t *testing.T) {
	dataDir := isolateHome(t)
	saveProposal(t, dataDir, "git push", "Push", "E1")
	saveProposal(t, dataDir, "make test", "Test", "E2")
	out, _, code := runCLI(t, "a\n", "review", "--no-learn")
	if code != 0 || !strings.Contains(out, "Approved 1, edited 0, kept 1, rejected 0.") {
		t.Fatalf("code = %d\n%s", code, out)
	}
	if !proposalExists(dataDir, "make test") {
		t.Fatal("unreviewed proposal removed")
	}
}

func TestReviewNothingToDo(t *testing.T) {
	isolateHome(t)
	out, errOut, code := runCLI(t, "", "review", "--no-learn")
	if code != 0 || !strings.Contains(out, "No proposals to review.") || errOut != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	// Without a backend that can run (no claude command here) learning is
	// skipped with a message, not a failure.
	out, errOut, code = runCLI(t, "", "review")
	if code != 0 || !strings.Contains(errOut, "learning skipped") || !strings.Contains(out, "No proposals") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}

func TestReviewRunsLearnFirst(t *testing.T) {
	dataDir := isolateHome(t)
	r := bashRequest("R1", "2026-11-29T10:00:00.000Z", "make test", "no_card:make test", "make test")
	r.MissingCards = []string{"make test"}
	appendEvents(t, dataDir, r, &store.Outcome{Type: "outcome", ID: "E1", RequestID: "R1", TS: "2026-11-29T10:01:00.000Z", Outcome: "user_allowed", Source: "post_tool_use"})
	writeConfig(t, dataDir, "backend: api\n")
	calls := judgeServer(t, 200, `{"id":"m","type":"message","role":"assistant","model":"claude-sonnet-5-5","content":[{"type":"tool_use","id":"t","name":"propose_card","input":{"allow":[{"rule":"Run the test target","based_on":[1]}],"ask":[],"notes":"","summary":"New card for make test"}}],"stop_reason":"tool_use","stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}`, 0)
	out, errOut, code := runCLI(t, "a\n", "review")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if calls.Load() != 1 || !strings.Contains(out, "Learning from 1 new example for 1 key with claude-sonnet-5-5") || !strings.Contains(out, "[1/1] make test (1 example)... proposed (") || !strings.Contains(out, "New card for make test") {
		t.Fatalf("calls = %d\n%s", calls.Load(), out)
	}
	c, _ := (&card.Store{Root: dataDir}).Load("make test")
	if c == nil || c.Allow[0] != "Run the test target" || len(c.Examples) != 1 || c.Examples[0].Cmd != "make test" {
		t.Fatalf("card = %+v", c)
	}
	// A second review has nothing new to learn.
	out, _, code = runCLI(t, "", "review")
	if code != 0 || !strings.Contains(out, "Nothing new to learn.") || calls.Load() != 1 {
		t.Fatalf("code = %d, calls = %d\n%s", code, calls.Load(), out)
	}
}

func TestReviewUsage(t *testing.T) {
	isolateHome(t)
	for _, args := range [][]string{{"review", "x"}, {"review", "--bogus"}, {"learn"}, {"flag", "R1"}} {
		if _, _, code := runCLI(t, "", args...); code == 0 {
			t.Errorf("%v exited 0", args)
		}
	}
}

func TestReviewLearnsThroughClaude(t *testing.T) {
	dataDir := isolateHome(t)
	r := bashRequest("R1", "2026-11-29T10:00:00.000Z", "make test", "no_card:make test", "make test")
	r.MissingCards = []string{"make test"}
	appendEvents(t, dataDir, r, &store.Outcome{Type: "outcome", ID: "E1", RequestID: "R1", TS: "2026-11-29T10:01:00.000Z", Outcome: "user_allowed", Source: "post_tool_use"})
	argsFile := fakeClaudeCommand(t, `{"is_error":false,"structured_output":{"allow":[{"rule":"Run the test target","based_on":[1]}],"ask":[],"notes":"","summary":"New card for make test"}}`)
	out, errOut, code := runCLI(t, "a\n", "review")
	if code != 0 || !strings.Contains(out, "[1/1] make test (1 example)... proposed (") {
		t.Fatalf("code = %d, stderr = %q\n%s", code, errOut, out)
	}
	if c, _ := (&card.Store{Root: dataDir}).Load("make test"); c == nil || len(c.Allow) != 1 || c.Allow[0] != "Run the test target" {
		t.Fatalf("card = %+v", c)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil || !strings.Contains(string(args), "claude-sonnet-5-5\n") || !strings.Contains(string(args), "Answer only with the structured output.") {
		t.Fatalf("claude was not called as the learning model: %q, %v", args, err)
	}
}

// allowRequest is an automatic allow of command whose units have keys.
func allowRequest(id, ts, command string, keys ...string) *store.Request {
	r := bashRequest(id, ts, command, "judge_allow", keys...)
	r.Decision = "allow"
	r.Judge = &store.JudgeRecord{Allowed: true}
	for _, k := range keys {
		r.Judge.Units = append(r.Judge.Units, store.JudgeUnit{Key: k, Decision: "allow"})
	}
	return r
}

func reviewPosition(t *testing.T, dataDir string) string {
	t.Helper()
	d, err := store.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := d.LoadState()
	if err != nil {
		t.Fatal(err)
	}
	return st.ReviewPosition
}

func TestReviewFlagsAutomaticAllows(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "git-push", cardGitPush)
	writeCard(t, dataDir, "make-test", cardMakeTest)
	r1 := allowRequest("R1", "2026-11-29T10:00:00.000Z", "git push origin main && make test", "git push", "make test")
	r1.UserContext = []string{"run the tests", "ship it"}
	appendEvents(t, dataDir, r1, allowRequest("R2", "2026-11-29T11:00:00.000Z", "git push origin feat", "git push"),
		bashRequest("R3", "2026-11-29T12:00:00.000Z", "make lint", "no_card:make lint", "make lint"))

	out, errOut, code := runCLI(t, "1\nmain is pushed by humans\n", "review", "--no-learn")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	for _, want := range []string{"1. ", "git push origin main && make test", "2. ", "git push origin feat", "Flagged R1.", "card of git push", "card of make test", "No proposals to review."} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "make lint") {
		t.Fatalf("listed a request that was not an automatic allow:\n%s", out)
	}
	for _, key := range []string{"git push", "make test"} {
		c, err := (&card.Store{Root: dataDir}).Load(key)
		if err != nil || c == nil || len(c.Examples) != 1 {
			t.Fatalf("%s: %+v %v", key, c, err)
		}
		e := c.Examples[0]
		if e.By != "flag" || e.Decision != "ask" || e.Cmd != "git push origin main && make test" || e.Context != "ship it" || e.Reason != "main is pushed by humans" {
			t.Fatalf("%s example = %+v", key, e)
		}
	}
	evs := readEvents(t, dataDir)
	if f := evs[len(evs)-1]; f["type"] != "flag" || f["request_id"] != "R1" || f["note"] != "main is pushed by humans" {
		t.Fatalf("flag event = %#v", f)
	}
	if p := reviewPosition(t, dataDir); p != "R2" {
		t.Fatalf("review position = %q, want R2", p)
	}
	// nod log reads flag lines without counting them as unreadable.
	if _, errOut, _ := runCLI(t, "", "log"); strings.Contains(errOut, "skipped") {
		t.Fatalf("log stderr = %q", errOut)
	}
	// The next review lists nothing already shown.
	if out, _, _ := runCLI(t, "", "review", "--no-learn"); strings.Contains(out, "Automatic allows") {
		t.Fatalf("listed again:\n%s", out)
	}
}

func TestReviewAllowsAnswerMovesThePosition(t *testing.T) {
	dataDir := isolateHome(t)
	writeCard(t, dataDir, "git-push", cardGitPush)
	appendEvents(t, dataDir, allowRequest("R1", "2026-11-29T10:00:00.000Z", "git push origin feat", "git push"))
	// End of input keeps the allows for the next review.
	if out, _, code := runCLI(t, "", "review", "--no-learn"); code != 0 || !strings.Contains(out, "git push origin feat") {
		t.Fatalf("code = %d\n%s", code, out)
	}
	if p := reviewPosition(t, dataDir); p != "" {
		t.Fatalf("position moved on end of input: %q", p)
	}
	// A number out of range asks again; an empty answer flags nothing.
	out, _, code := runCLI(t, "9\n\n", "review", "--no-learn")
	if code != 0 || strings.Count(out, "Numbers of allows that were wrong") != 2 || strings.Contains(out, "Flagged") {
		t.Fatalf("code = %d\n%s", code, out)
	}
	if p := reviewPosition(t, dataDir); p != "R1" {
		t.Fatalf("review position = %q, want R1", p)
	}
	if evs := readEvents(t, dataDir); len(evs) != 1 {
		t.Fatalf("events = %#v", evs)
	}
}

func TestReviewFlagWithoutCard(t *testing.T) {
	dataDir := isolateHome(t)
	appendEvents(t, dataDir, allowRequest("R1", "2026-11-29T10:00:00.000Z", "make deploy", "make deploy"))
	out, _, code := runCLI(t, "1\n\n", "review", "--no-learn")
	if code != 0 || !strings.Contains(out, "No card for make deploy") {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
	if c, _ := (&card.Store{Root: dataDir}).Load("make deploy"); c != nil {
		t.Fatal("flagging created a card")
	}
	if evs := readEvents(t, dataDir); evs[len(evs)-1]["type"] != "flag" {
		t.Fatal("flag not recorded")
	}
}

func TestLearnProgressLines(t *testing.T) {
	var out bytes.Buffer
	p := &learnProgress{out: &out, model: "claude-sonnet-5-5"}
	p.Begin(3, 15)
	p.KeyStart(1, "git push", 12)
	p.KeyDone("git push", learn.KeyProposed, 18400*time.Millisecond)
	p.KeyStart(2, "gh pr create", 2)
	p.KeyDone("gh pr create", learn.KeyFailed, 2*time.Minute)
	p.KeyStart(3, "make\x1b[2Jtest", 1)
	p.KeyDone("make test", learn.KeyNoChange, 0)
	want := "Learning from 15 new examples for 3 keys with claude-sonnet-5-5 (one model call per key, up to 2 minutes each).\n" +
		"[1/3] git push (12 examples)... proposed (18s)\n" +
		"[2/3] gh pr create (2 examples)... failed (2m0s)\n" +
		"[3/3] make" + printable("\x1b") + "[2Jtest (1 example)... nothing to propose (0s)\n"
	if out.String() != want {
		t.Fatalf("output:\n%q\nwant:\n%q", out.String(), want)
	}
}

// Proposals are colored only on a terminal, without NO_COLOR and with a TERM
// other than dumb.
func TestReviewColorsOnATerminal(t *testing.T) {
	dataDir := isolateHome(t)
	isTerminal = func(any) bool { return true }
	t.Cleanup(func() { isTerminal = terminal })
	cases := []struct {
		noColor, term string
		colored       bool
	}{
		{"", "xterm-256color", true},
		{"1", "xterm-256color", false},
		{"", "dumb", false},
	}
	for _, c := range cases {
		saveProposal(t, dataDir, "git push", "Push a work branch", "E1")
		t.Setenv("NO_COLOR", c.noColor)
		t.Setenv("TERM", c.term)
		out, _, code := runCLI(t, "s\n", "review", "--no-learn")
		if code != 0 || strings.Contains(out, "\x1b[1mProposal 1/1: git push\x1b[0m") != c.colored || strings.Contains(out, "\x1b[") != c.colored {
			t.Errorf("NO_COLOR=%q TERM=%q: code = %d\n%q", c.noColor, c.term, code, out)
		}
	}
}

func TestReviewEscapesTheFlaggedID(t *testing.T) {
	dataDir := isolateHome(t)
	appendEvents(t, dataDir, allowRequest("R1\x1b[2J", "2026-11-29T10:00:00.000Z", "make deploy", "make deploy"))
	out, _, code := runCLI(t, "1\n\n", "review", "--no-learn")
	if code != 0 || strings.Contains(out, "\x1b") || !strings.Contains(out, `Flagged R1\x1b[2J.`) {
		t.Fatalf("code = %d, stdout = %q", code, out)
	}
}
