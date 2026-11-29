package review

import (
	"strings"
	"testing"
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
