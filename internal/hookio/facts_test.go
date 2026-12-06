package hookio

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/store"
)

// TestFactsOnlyOnTheJudgePath checks that a request event carries facts when
// the call goes to the judge, and none in record mode or when a hard rule
// stops it.
func TestFactsOnlyOnTheJudgePath(t *testing.T) {
	for _, c := range []struct {
		mode, cmd string
		want      bool
	}{
		{config.ModeShadow, "cat /etc/hosts", true},
		{config.ModeRecord, "cat /etc/hosts", false},
		{config.ModeShadow, "cat ~/.ssh/config", false},
	} {
		a := newApp(t)
		a.Home = t.TempDir()
		a.Config.Mode = c.mode
		saveCard(t, a, "key: cat\nallow:\n  - Read files\n")
		ti, _ := json.Marshal(map[string]string{"command": c.cmd})
		in := &PermissionRequest{Common: Common{SessionID: "s1", Cwd: t.TempDir(), PermissionMode: "default", HookEventName: EventPermissionRequest}, ToolName: "Bash", ToolInput: ti}
		if _, err := a.PermissionRequest(context.Background(), in); err != nil {
			t.Fatal(err)
		}
		ev, err := a.Dir.LoadEvents()
		if err != nil || len(ev.Requests) != 1 {
			t.Fatalf("events = %+v, %v", ev, err)
		}
		facts := ev.Requests[0].Facts
		if got := len(facts) > 0; got != c.want {
			t.Errorf("%s %q: facts %+v, want any: %v", c.mode, c.cmd, facts, c.want)
		}
		if c.want && (facts[0] != store.Fact{Unit: 0, Kind: store.FactZone, Value: "/etc/hosts", Detail: "system"}) {
			t.Errorf("facts = %+v", facts)
		}
	}
}
