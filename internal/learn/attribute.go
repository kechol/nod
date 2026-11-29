// Package learn turns settled outcomes into card change proposals (spec §9.1)
// and decides which keys an outcome belongs to (spec §7.3).
package learn

import (
	"strings"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// AttributedKeys returns the keys an outcome of r is attributed to (spec
// §7.3): the keys that had no card; otherwise the keys the judge asked on;
// otherwise every non-trivial key. A request that fell through because of a
// hard rule is attributed to nothing, so it never feeds examples or learning.
func AttributedKeys(r *store.Request) []string {
	if strings.HasPrefix(r.Reason, "hard:") {
		return nil
	}
	if len(r.MissingCards) > 0 {
		return distinct(r.MissingCards)
	}
	if r.Judge != nil {
		var asked []string
		for _, u := range r.Judge.Units {
			if u.Decision != "allow" {
				asked = append(asked, u.Key)
			}
		}
		if len(asked) > 0 {
			return distinct(asked)
		}
	}
	var keys []string
	for _, u := range r.Units {
		if !shell.IsTrivial(u) {
			keys = append(keys, u.Key)
		}
	}
	return distinct(keys)
}

func distinct(keys []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}
