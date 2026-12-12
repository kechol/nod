package hookio

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/store"
)

var denyNow = time.Date(2026, 11, 30, 15, 0, 0, 0, time.Local)

func newApp(t *testing.T) *App {
	t.Helper()
	d, err := store.Open(filepath.Join(t.TempDir(), "nod"))
	if err != nil {
		t.Fatal(err)
	}
	return &App{Dir: d, Config: config.Default(), Now: func() time.Time { return denyNow }}
}

func saveCard(t *testing.T, a *App, src string) {
	t.Helper()
	c, err := card.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := (&card.Store{Root: a.Dir.Root}).Update(c.Key, func(*card.Card) (*card.Card, error) { return c, nil }); err != nil {
		t.Fatal(err)
	}
}

// request runs a Bash PermissionRequest through the app and returns the
// pending it left behind.
func request(t *testing.T, a *App, command string) *store.Pending {
	t.Helper()
	ti, _ := json.Marshal(map[string]string{"command": command})
	in := &PermissionRequest{Common: Common{SessionID: "s1", Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: ti}
	if d, err := a.PermissionRequest(context.Background(), in); err != nil || d != nil {
		t.Fatalf("PermissionRequest = %v, %v", d, err)
	}
	hash, _ := store.InputHash("Bash", ti)
	p, err := a.Dir.TakePending("s1", hash)
	if err != nil || p == nil {
		t.Fatalf("pending = %v, %v", p, err)
	}
	return p
}

func loadCard(t *testing.T, a *App, key string) *card.Card {
	t.Helper()
	c, err := (&card.Store{Root: a.Dir.Root}).Load(key)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDenialWithReasonAddsAskExample(t *testing.T) {
	a := newApp(t)
	saveCard(t, a, "key: git push\nallow: [Push a work branch]\n")
	// record mode with every card present: attributed to all non-trivial keys
	p := request(t, a, "git push --force origin feat")
	if len(p.Keys) != 1 || p.Keys[0] != "git push" || p.Command != "git push --force origin feat" {
		t.Fatalf("pending = %+v", p)
	}
	if err := a.SettleOutcome(denyNow, p, store.OutcomeUserDenied, store.SourceTranscript, "No force push; use a new branch"); err != nil {
		t.Fatal(err)
	}
	c := loadCard(t, a, "git push")
	if len(c.Examples) != 1 {
		t.Fatalf("examples = %+v", c.Examples)
	}
	e := c.Examples[0]
	if e.Decision != "ask" || e.By != "user" || e.Reason != "No force push; use a new branch" || e.Cmd != "git push --force origin feat" || e.At != "2026-11-30" {
		t.Fatalf("example = %+v", e)
	}
	evs, _ := a.Dir.LoadEvents()
	o := evs.Outcomes[p.RequestID]
	if o == nil || o.Outcome != "user_denied" || o.Source != "transcript" || o.DenyReason == nil || *o.DenyReason != "No force push; use a new branch" {
		t.Fatalf("outcome = %+v", o)
	}
}

func TestDenialWithoutReasonAddsNothing(t *testing.T) {
	a := newApp(t)
	saveCard(t, a, "key: git push\nallow: [Push a work branch]\n")
	p := request(t, a, "git push origin feat")
	for _, reason := range []string{"", "   "} {
		if err := a.SettleOutcome(denyNow, p, store.OutcomeUserDenied, store.SourceTranscript, reason); err != nil {
			t.Fatal(err)
		}
	}
	if c := loadCard(t, a, "git push"); len(c.Examples) != 0 {
		t.Fatalf("examples = %+v", c.Examples)
	}
	evs, _ := a.Dir.LoadEvents()
	if o := evs.Outcomes[p.RequestID]; o == nil || o.Outcome != "user_denied" {
		t.Fatalf("outcome not recorded: %+v", o)
	}
}

func TestDenialWithoutCardDoesNothing(t *testing.T) {
	a := newApp(t)
	p := request(t, a, "make deploy")
	if len(p.Keys) != 1 || p.Keys[0] != "make deploy" {
		t.Fatalf("keys = %v", p.Keys)
	}
	if err := a.SettleOutcome(denyNow, p, store.OutcomeUserDenied, store.SourceTranscript, "not today"); err != nil {
		t.Fatal(err)
	}
	if c := loadCard(t, a, "make deploy"); c != nil {
		t.Fatalf("a card was created: %+v", c)
	}
}

func TestDenialGoesToEveryAttributedCard(t *testing.T) {
	a := newApp(t)
	saveCard(t, a, "key: make test\nallow: [Run tests]\n")
	// git push and go vet have no card: they are the attributed keys, and
	// only cards that exist get the example.
	saveCard(t, a, "key: go vet\nallow: [vet]\n")
	p := request(t, a, "make test && git push && go vet")
	if len(p.Keys) != 1 || p.Keys[0] != "git push" {
		t.Fatalf("keys = %v", p.Keys)
	}
	if err := a.SettleOutcome(denyNow, p, store.OutcomeUserDenied, store.SourceTranscript, "do not push yet"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"make test", "go vet"} {
		if c := loadCard(t, a, key); len(c.Examples) != 0 {
			t.Errorf("%s got an example: %+v", key, c.Examples)
		}
	}
	// With every card present, all non-trivial keys are attributed.
	saveCard(t, a, "key: git push\nallow: [push]\n")
	p = request(t, a, "make test && git push && go vet")
	if err := a.SettleOutcome(denyNow, p, store.OutcomeUserDenied, store.SourceTranscript, "not now"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"make test", "git push", "go vet"} {
		if c := loadCard(t, a, key); len(c.Examples) != 1 || c.Examples[0].Reason != "not now" {
			t.Errorf("%s examples = %+v", key, c.Examples)
		}
	}
}

func TestDenialOfHardRuleRequestAddsNothing(t *testing.T) {
	a := newApp(t)
	saveCard(t, a, "key: sudo\nallow: [x]\n")
	p := request(t, a, "sudo ls")
	if p.Reason != "hard:privilege" || p.Keys != nil {
		t.Fatalf("pending = %+v", p)
	}
	if err := a.SettleOutcome(denyNow, p, store.OutcomeUserDenied, store.SourceTranscript, "no sudo"); err != nil {
		t.Fatal(err)
	}
	if c := loadCard(t, a, "sudo"); len(c.Examples) != 0 {
		t.Fatalf("examples = %+v", c.Examples)
	}
}

func TestAllowedOutcomeAddsNothing(t *testing.T) {
	a := newApp(t)
	saveCard(t, a, "key: git push\nallow: [push]\n")
	p := request(t, a, "git push")
	if err := a.SettleOutcome(denyNow, p, store.OutcomeUserAllowed, store.SourcePostToolUse, ""); err != nil {
		t.Fatal(err)
	}
	if c := loadCard(t, a, "git push"); len(c.Examples) != 0 {
		t.Fatalf("examples = %+v", c.Examples)
	}
}
