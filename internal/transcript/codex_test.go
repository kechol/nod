package transcript

import (
	"path/filepath"
	"slices"
	"testing"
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

func TestCodexFind(t *testing.T) {
	cases := []struct {
		command string
		want    Answer
	}{
		{"make test", Allowed},
		// The latest run of git push was declined, after an earlier one ran.
		{"git push", NotFound},
		{"git push --force", NotFound},
		// Its payload is a string, not the object the reader knows.
		{"make deploy", NotFound},
		{"make", NotFound},
		{"rm -rf build", NotFound},
	}
	for _, c := range cases {
		got, err := CodexFind(rollout, c.command)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("CodexFind(%q) = %v, want %v", c.command, got, c.want)
		}
	}
}

func TestCodexMissingRolloutIsNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "none.jsonl")
	if got, err := CodexFind(missing, "git push"); err != nil || got != NotFound {
		t.Fatalf("CodexFind = %v, %v", got, err)
	}
	if got, err := CodexUserMessages(missing, 3, 500); err != nil || got != nil {
		t.Fatalf("CodexUserMessages = %q, %v", got, err)
	}
}
