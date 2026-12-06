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
	for i := 1; i <= MaxAllowsShown+5; i++ {
		evs.Requests = append(evs.Requests, &store.Request{ID: fmt.Sprintf("R%03d", i), Decision: store.DecisionAllow})
		evs.Requests = append(evs.Requests, &store.Request{ID: fmt.Sprintf("R%03dx", i), Decision: store.DecisionFallthrough})
	}
	allows, older := AutoAllows(evs, "R002")
	if len(allows) != MaxAllowsShown || older != 3 || allows[0].ID != "R006" || allows[len(allows)-1].ID != fmt.Sprintf("R%03d", MaxAllowsShown+5) {
		t.Fatalf("got %d allows from %s, %d older", len(allows), allows[0].ID, older)
	}
	if allows, older := AutoAllows(evs, fmt.Sprintf("R%03d", MaxAllowsShown+5)); len(allows) != 0 || older != 0 {
		t.Fatalf("after the newest: %d, %d", len(allows), older)
	}
}
