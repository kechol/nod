// Package stats aggregates the event log for `nod stats` (spec §9.4).
package stats

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// NoKey groups requests that have no non-trivial unit.
const NoKey = "(no key)"

// shadowAllow is the reason recorded when the judge allowed in shadow mode.
const shadowAllow = "shadow_allow"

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

// Judge summarizes the judge's work in a window.
type Judge struct {
	Calls int // requests with a judge record
	// ShadowAllows are requests the judge allowed in shadow mode;
	// AgreedAllows of them the user also allowed and DisagreedAllows the user
	// denied. Unknown and pending outcomes count in neither.
	ShadowAllows    int
	AgreedAllows    int
	DisagreedAllows int
	LatenciesMS     []int64 // sorted
}

// AgreementRate is the share of settled shadow allows that the user also
// allowed; ok is false when there is none.
func (j Judge) AgreementRate() (rate float64, ok bool) {
	n := j.AgreedAllows + j.DisagreedAllows
	if n == 0 {
		return 0, false
	}
	return float64(j.AgreedAllows) / float64(n), true
}

// Percentile returns the nearest-rank q-th percentile (0 < q <= 1) of the
// judge latency; ok is false without judge calls.
func (j Judge) Percentile(q float64) (ms int64, ok bool) {
	n := len(j.LatenciesMS)
	if n == 0 {
		return 0, false
	}
	rank := int(math.Ceil(q * float64(n)))
	if rank < 1 {
		rank = 1
	}
	return j.LatenciesMS[rank-1], true
}

// AutomationRate is the share of requests nod allowed automatically.
func (r *Report) AutomationRate() (float64, bool) {
	if r.Total.Requests == 0 {
		return 0, false
	}
	return float64(r.Total.Allow) / float64(r.Total.Requests), true
}

// ShadowAllowRate is the share of requests the judge would have allowed in
// shadow mode.
func (r *Report) ShadowAllowRate() (float64, bool) {
	if r.Total.Requests == 0 {
		return 0, false
	}
	return float64(r.Judge.ShadowAllows) / float64(r.Total.Requests), true
}

// Report is the aggregate of the requests in a window.
type Report struct {
	Since            time.Time // zero for all time
	Total            Counts
	Judge            Judge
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
		if r.Judge != nil {
			rep.Judge.Calls++
			rep.Judge.LatenciesMS = append(rep.Judge.LatenciesMS, r.Judge.LatencyMS)
		}
		if r.Reason == shadowAllow {
			rep.Judge.ShadowAllows++
			switch {
			case o == nil:
			case o.Outcome == store.OutcomeUserAllowed:
				rep.Judge.AgreedAllows++
			case o.Outcome == store.OutcomeUserDenied:
				rep.Judge.DisagreedAllows++
			}
		}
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
	sort.Slice(rep.Judge.LatenciesMS, func(i, j int) bool { return rep.Judge.LatenciesMS[i] < rep.Judge.LatenciesMS[j] })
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
