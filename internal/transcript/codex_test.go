package transcript

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

var rollout = filepath.Join("testdata", "rollout.jsonl")

func TestCodexUserMessagesReadsOnlyUserMessageItems(t *testing.T) {
	got, err := CodexUserMessages(rollout, 3, 500)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Push the branch", "Now force it", "Run the tests, then push again"}
	if !slices.Equal(got, want) {
		t.Fatalf("messages = %q, want %q", got, want)
	}
	if got, _ := CodexUserMessages(rollout, 1, 7); !slices.Equal(got, []string{"Run the…"}) {
		t.Fatalf("last message cut to 7 = %q", got)
	}
}

func TestCodexFindReadsTheFirstRunAfterTheRequest(t *testing.T) {
	at := func(clock string) time.Time {
		t.Helper()
		ts, err := time.Parse(time.RFC3339Nano, "2026-12-14T"+clock+"Z")
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	cases := []struct {
		name    string
		command string
		asked   string
		want    Answer
	}{
		{"ran", "make test", "10:00:14.000", Allowed},
		{"ran and exited non-zero", "make check", "10:00:14.000", Allowed},
		{"the earlier of two runs", "git push", "10:00:03.000", Allowed},
		{"declined", "git push", "10:00:15.500", Denied},
		{"only runs before the request", "git push", "10:00:17.000", NotFound},
		{"only an earlier run that completed", "make test", "10:00:16.000", NotFound},
		// The model ran it again in the sandbox after the user refused.
		{"declined, then run again", "git push --force", "10:00:11.000", Denied},
		{"payload is a string", "make deploy", "10:00:00.000", NotFound},
		{"no timestamp", "make lint", "10:00:00.000", NotFound},
		{"only a prefix", "make", "10:00:00.000", NotFound},
		{"answered by the automatic review", "make release", "10:00:20.500", NotFound},
		{"declined by the automatic review", "make publish", "10:00:20.500", NotFound},
		{"no turn_context", "make docs", "10:00:21.500", NotFound},
		{"never run", "rm -rf build", "10:00:00.000", NotFound},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := CodexFind(rollout, c.command, at(c.asked))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("CodexFind(%q, %s) = %v, want %v", c.command, c.asked, got, c.want)
			}
		})
	}
}

func TestCodexUserAnswersReadsTheTurnContext(t *testing.T) {
	cases := []struct {
		turn string
		want bool
	}{
		{"t1", true},
		{"t3", true},
		{"t4", false}, // approvals_reviewer: auto_review
		{"t5", false}, // no turn_context
		{"", false},
	}
	for _, c := range cases {
		got, err := CodexUserAnswers(rollout, c.turn)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("CodexUserAnswers(%q) = %v, want %v", c.turn, got, c.want)
		}
	}
}

func TestCodexMissingRolloutIsNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.jsonl")
	if got, err := CodexFind(missing, "git push", time.Time{}); err != nil || got != NotFound {
		t.Fatalf("CodexFind = %v, %v", got, err)
	}
	if got, err := CodexUserAnswers(missing, "t1"); err != nil || got {
		t.Fatalf("CodexUserAnswers = %v, %v", got, err)
	}
	if got, err := CodexUserMessages(missing, 3, 500); err != nil || got != nil {
		t.Fatalf("CodexUserMessages = %q, %v", got, err)
	}
}
