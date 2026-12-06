package store

import (
	"encoding/json"
)

// Events is the decoded event log.
type Events struct {
	Requests []*Request
	// Outcomes maps a request ID to the last outcome recorded for it.
	Outcomes map[string]*Outcome
	// OutcomeList holds every outcome event in log order.
	OutcomeList []*Outcome
	Flags       []*Flag
	// Skipped counts lines that were not valid events.
	Skipped int
}

// LoadEvents reads every event file. Lines that do not decode, or whose type
// is unknown, are counted in Skipped instead of failing the whole read.
func (d *Dir) LoadEvents() (*Events, error) {
	evs := &Events{Outcomes: map[string]*Outcome{}}
	err := d.EachEventLine(func(line []byte) error {
		var head struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(line, &head); err != nil {
			evs.Skipped++
			return nil
		}
		switch head.Type {
		case TypeRequest:
			var r Request
			if err := json.Unmarshal(line, &r); err != nil || r.ID == "" {
				evs.Skipped++
				return nil
			}
			evs.Requests = append(evs.Requests, &r)
		case TypeOutcome:
			var o Outcome
			if err := json.Unmarshal(line, &o); err != nil || o.RequestID == "" {
				evs.Skipped++
				return nil
			}
			evs.Outcomes[o.RequestID] = &o
			evs.OutcomeList = append(evs.OutcomeList, &o)
		case TypeFlag:
			var f Flag
			if err := json.Unmarshal(line, &f); err != nil || f.RequestID == "" {
				evs.Skipped++
				return nil
			}
			evs.Flags = append(evs.Flags, &f)
		default:
			evs.Skipped++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return evs, nil
}

// Request returns the request with id, or nil.
func (e *Events) Request(id string) *Request {
	for _, r := range e.Requests {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// Keys returns the distinct unit keys of r in order.
func (r *Request) Keys() []string {
	var keys []string
	seen := map[string]bool{}
	for _, u := range r.Units {
		if u.Key == "" || seen[u.Key] {
			continue
		}
		seen[u.Key] = true
		keys = append(keys, u.Key)
	}
	return keys
}

// LastUserContext returns the latest user message stored with r, or "".
func (r *Request) LastUserContext() string {
	if len(r.UserContext) == 0 {
		return ""
	}
	return r.UserContext[len(r.UserContext)-1]
}
