package review

import (
	"fmt"
	"strings"
	"testing"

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
