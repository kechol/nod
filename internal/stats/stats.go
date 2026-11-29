// Package stats aggregates the event log for `nod stats` (spec §9.4).
package stats

import (
	"sort"
	"strings"
	"time"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// NoKey groups requests that have no non-trivial unit.
const NoKey = "(no key)"

// Counts are the figures kept for all requests and for each key.
type Counts struct {
	Requests    int
	Allow       int // automatic allow by nod
	Deny        int
	Fallthrough int
	UserAllowed int
	UserDenied  int
	Unknown     int
	Pending     int // no outcome yet
}

func (c *Counts) add(r *store.Request, o *store.Outcome) {
	c.Requests++
	switch r.Decision {
	case store.DecisionAllow:
		c.Allow++
	case store.DecisionDeny:
		c.Deny++
	default:
		c.Fallthrough++
	}
	switch {
	case o == nil:
		c.Pending++
	case o.Outcome == store.OutcomeUserAllowed:
		c.UserAllowed++
	case o.Outcome == store.OutcomeUserDenied:
		c.UserDenied++
	default:
		c.Unknown++
	}
}

// KeyCounts are the counts of one key.
type KeyCounts struct {
	Key string
	Counts
	Reasons map[string]int
}

// Report is the aggregate of the requests in a window.
type Report struct {
	Since            time.Time // zero for all time
	Total            Counts
	Reasons          map[string]int // fallthrough reason class
	ByPermissionMode map[string]int
	Keys             []KeyCounts // sorted by requests, then key
}

// Renormalize returns the units a request would get today. Keys recorded by
// older versions are replaced by it; nil keeps the recorded units.
type Renormalize func(r *store.Request) []shell.Unit

// ReasonClass groups reasons for counting: no_card:<key> and card_ask:<key>
// count by their prefix, other reasons (including hard:<rule>) as they are.
func ReasonClass(reason string) string {
	for _, p := range []string{"no_card:", "card_ask:"} {
		if strings.HasPrefix(reason, p) {
			return strings.TrimSuffix(p, ":")
		}
	}
	return reason
}

// Compute aggregates the requests at or after since (all when zero).
func Compute(evs *store.Events, since time.Time, renorm Renormalize) *Report {
	rep := &Report{Since: since, Reasons: map[string]int{}, ByPermissionMode: map[string]int{}}
	keys := map[string]*KeyCounts{}
	for _, r := range evs.Requests {
		if !since.IsZero() {
			ts, err := time.Parse(time.RFC3339Nano, r.TS)
			if err != nil || ts.Before(since) {
				continue
			}
		}
		o := evs.Outcomes[r.ID]
		rep.Total.add(r, o)
		if r.Decision == store.DecisionFallthrough {
			rep.Reasons[ReasonClass(r.Reason)]++
		}
		mode := r.PermissionMode
		if mode == "" {
			mode = "(unknown)"
		}
		rep.ByPermissionMode[mode]++

		units := r.Units
		if renorm != nil {
			if u := renorm(r); u != nil {
				units = u
			}
		}
		for _, k := range requestKeys(units) {
			kc := keys[k]
			if kc == nil {
				kc = &KeyCounts{Key: k, Reasons: map[string]int{}}
				keys[k] = kc
			}
			kc.add(r, o)
			if r.Decision == store.DecisionFallthrough {
				kc.Reasons[ReasonClass(r.Reason)]++
			}
		}
	}
	for _, kc := range keys {
		rep.Keys = append(rep.Keys, *kc)
	}
	sort.Slice(rep.Keys, func(i, j int) bool {
		if rep.Keys[i].Requests != rep.Keys[j].Requests {
			return rep.Keys[i].Requests > rep.Keys[j].Requests
		}
		return rep.Keys[i].Key < rep.Keys[j].Key
	})
	return rep
}

// requestKeys are the distinct keys of the non-trivial units, or NoKey.
func requestKeys(units []shell.Unit) []string {
	var keys []string
	seen := map[string]bool{}
	for _, u := range units {
		if shell.IsTrivial(u) || seen[u.Key] {
			continue
		}
		seen[u.Key] = true
		keys = append(keys, u.Key)
	}
	if len(keys) == 0 {
		return []string{NoKey}
	}
	return keys
}

// ParseSince turns "7d", "12h", "30m", "2w" or an RFC 3339 date or time into
// the start of the window relative to now.
func ParseSince(s string, now time.Time) (time.Time, bool) {
	if s == "" {
		return time.Time{}, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t, true
	}
	if len(s) < 2 {
		return time.Time{}, false
	}
	n := 0
	for _, c := range s[:len(s)-1] {
		if c < '0' || c > '9' || n > 1e6 {
			return time.Time{}, false
		}
		n = n*10 + int(c-'0')
	}
	unit := map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}[s[len(s)-1]]
	if unit == 0 || n == 0 {
		return time.Time{}, false
	}
	return now.Add(-time.Duration(n) * unit), true
}
