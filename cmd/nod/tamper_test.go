package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kechol/nod/internal/card"
)

func warnings(t *testing.T, args ...string) string {
	t.Helper()
	_, errOut, code := runCLI(t, "", args...)
	if code != 0 {
		t.Fatalf("%v: code %d, stderr %q", args, code, errOut)
	}
	return errOut
}

var terminal = isTerminal

func TestTamperWarnings(t *testing.T) {
	dataDir := isolateHome(t)
	if _, _, code := runCLI(t, "", "init"); code != 0 {
		t.Fatal("init failed")
	}
	cards := &card.Store{Root: dataDir}
	c, _ := card.Parse([]byte(cardGitPush))
	if err := cards.Update(c.Key, func(*card.Card) (*card.Card, error) { return c, nil }); err != nil {
		t.Fatal(err)
	}
	// Everything was written by nod: no warning.
	for _, cmd := range [][]string{{"stats"}, {"review", "--no-learn"}} {
		if w := warnings(t, cmd...); strings.Contains(w, "warning") {
			t.Fatalf("%v warned: %q", cmd, w)
		}
	}

	// Changed outside nod.
	path := card.Path(dataDir, "git push")
	if err := os.WriteFile(path, []byte(cardGitPush+"  - Push anything anywhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range [][]string{{"stats"}, {"review", "--no-learn"}} {
		if w := warnings(t, cmd...); !strings.Contains(w, "warning: cards/git-push.yaml was changed outside nod") {
			t.Fatalf("%v: %q", cmd, w)
		}
	}
	// Written by nod again: the warning goes away.
	c, _ = cards.Load("git push")
	if err := cards.Update(c.Key, func(*card.Card) (*card.Card, error) { return c, nil }); err != nil {
		t.Fatal(err)
	}
	if w := warnings(t, "stats"); strings.Contains(w, "warning") {
		t.Fatalf("still warned: %q", w)
	}

	// A card nod never wrote, a removed card and an edited config.yaml.
	writeCard(t, dataDir, "rm", cardRmAsk)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "config.yaml"), []byte("mode: enforce\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := warnings(t, "stats")
	for _, want := range []string{
		"warning: cards/rm.yaml was not written by nod",
		"warning: cards/git-push.yaml was removed outside nod",
		"warning: config.yaml was changed outside nod",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("stderr lacks %q:\n%s", want, w)
		}
	}

	// Without a terminal (an agent's Bash tool) nothing is used up and
	// nod init does not record config.yaml.
	if _, errOut, code := runCLI(t, "", "init"); code != 0 || strings.Contains(errOut, "recorded") {
		t.Fatalf("init without a terminal: code %d, stderr %q", code, errOut)
	}
	if w := warnings(t, "stats"); !strings.Contains(w, "git-push.yaml was removed") || !strings.Contains(w, "config.yaml was changed") {
		t.Fatalf("stderr without a terminal:\n%s", w)
	}

	// At a terminal, the removed card is reported once and nod init records
	// config.yaml as the user's.
	isTerminal = func(any) bool { return true }
	t.Cleanup(func() { isTerminal = terminal })
	warnings(t, "stats")
	_, errOut, code := runCLI(t, "", "init")
	if code != 0 || !strings.Contains(errOut, "recorded its contents as yours") {
		t.Fatalf("init: code %d, stderr %q", code, errOut)
	}
	w = warnings(t, "stats")
	if strings.Contains(w, "git-push.yaml") || strings.Contains(w, "config.yaml") || !strings.Contains(w, "cards/rm.yaml was not written by nod") {
		t.Fatalf("stderr after init:\n%s", w)
	}
}

func TestTamperNoWarningAfterNodWrites(t *testing.T) {
	dataDir := isolateHome(t)
	// card edit, flagging and approving in review all write through nod.
	fakeEditor(t, cardGitPush)
	if _, _, code := runCLI(t, "", "card", "edit", "git push"); code != 0 {
		t.Fatal("card edit failed")
	}
	r := bashRequest("R1", "2026-11-29T10:00:00.000Z", "git push origin main", "judge_allow", "git push")
	r.Decision = "allow"
	appendEvents(t, dataDir, r)
	saveProposal(t, dataDir, "make test", "Run tests", "E1")
	if _, _, code := runCLI(t, "1\nwrong\na\n", "review", "--no-learn"); code != 0 {
		t.Fatal("review failed")
	}
	if w := warnings(t, "stats"); strings.Contains(w, "warning") {
		t.Fatalf("warned after nod's own writes: %q", w)
	}
}
