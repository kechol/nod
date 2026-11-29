package judge

import "fmt"

// UnitResult is the checked decision for one unit.
type UnitResult struct {
	Decision     string // allow or ask
	MatchedAllow *int   // the allow rule number, for an allowed unit
	Reason       string
	// Problem says why nod turned the judge's answer into ask; empty when
	// the answer was used as given.
	Problem string
}

// Result is the checked answer for one call.
type Result struct {
	Units []UnitResult
	// Allowed is true only when every unit is allowed after the checks.
	Allowed bool
}

// Check applies nod's checks to the judge's answer (spec §6.2): when the
// units do not match one to one, the whole call asks; a unit whose decision
// is unknown, or whose allow names no existing allow rule of its card, asks.
func Check(out *Output, in Input) Result {
	n := len(in.Units)
	res := Result{Units: make([]UnitResult, n)}
	whole := func(problem string) Result {
		for i := range res.Units {
			res.Units[i] = UnitResult{Decision: DecisionAsk, Problem: problem}
		}
		res.Allowed = false
		return res
	}
	if out == nil {
		return whole("no answer")
	}
	if len(out.Units) != n {
		return whole(fmt.Sprintf("answer has %d units, call has %d", len(out.Units), n))
	}
	byIndex := make([]*UnitDecision, n)
	for i := range out.Units {
		d := &out.Units[i]
		if d.Index == nil {
			return whole("a unit has no index")
		}
		idx := *d.Index
		if idx < 0 || idx >= n {
			return whole(fmt.Sprintf("unit index %d is out of range", idx))
		}
		if byIndex[idx] != nil {
			return whole(fmt.Sprintf("unit index %d appears twice", idx))
		}
		byIndex[idx] = d
	}
	res.Allowed = n > 0
	for i, d := range byIndex {
		r := UnitResult{Decision: DecisionAsk, Reason: d.Reason}
		switch d.Decision {
		case DecisionAllow:
			c := in.Units[i].Card
			switch {
			case d.MatchedAllow == nil:
				r.Problem = "allow without matched_allow"
			case c == nil || *d.MatchedAllow < 1 || *d.MatchedAllow > len(c.Allow):
				r.Problem = fmt.Sprintf("matched_allow %d is not an allow rule of the card", *d.MatchedAllow)
			default:
				r.Decision = DecisionAllow
				m := *d.MatchedAllow
				r.MatchedAllow = &m
			}
		case DecisionAsk:
		default:
			r.Problem = fmt.Sprintf("unknown decision %q", d.Decision)
		}
		if r.Decision != DecisionAllow {
			res.Allowed = false
		}
		res.Units[i] = r
	}
	return res
}
