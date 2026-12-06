package judge

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/shell"
)

type fakeCaller struct {
	raw string
	err error
}

func (f fakeCaller) Call(context.Context, backend.Prompt) (json.RawMessage, error) {
	return json.RawMessage(f.raw), f.err
}

// twoUnits has a card with two allow rules for the first unit and one allow
// rule for the second.
func twoUnits() Input {
	return Input{ToolName: "Bash", Command: "make test && git push", Units: []UnitInput{
		{Unit: shell.Unit{Key: "make test"}, Card: &card.Card{Key: "make test", Allow: []string{"run tests", "run lint"}}},
		{Unit: shell.Unit{Key: "git push"}, Card: &card.Card{Key: "git push", Allow: []string{"push a work branch"}}},
	}}
}

func decide(t *testing.T, raw string) (Result, error) {
	t.Helper()
	j := &Judge{Caller: fakeCaller{raw: raw}, Limits: Limits{Messages: 3, MaxChars: 500}}
	return j.Decide(context.Background(), twoUnits())
}

func TestValidAnswers(t *testing.T) {
	res, err := decide(t, `{"units":[{"index":0,"decision":"allow","matched_allow":2,"reason":"lint"},{"index":1,"decision":"allow","matched_allow":1,"reason":"branch"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Allowed || *res.Units[0].MatchedAllow != 2 || *res.Units[1].MatchedAllow != 1 || res.Units[0].Problem != "" {
		t.Fatalf("%+v", res)
	}
	// Order in the answer does not matter; the index does.
	res, _ = decide(t, `{"units":[{"index":1,"decision":"ask","matched_allow":null,"reason":"force"},{"index":0,"decision":"allow","matched_allow":1,"reason":"tests"}]}`)
	if res.Allowed || res.Units[0].Decision != "allow" || res.Units[1].Decision != "ask" || res.Units[1].Reason != "force" || res.Units[1].Problem != "" {
		t.Fatalf("%+v", res)
	}
}

// Every malformed answer must end in ask; none may allow.
func TestInvalidAnswersAsk(t *testing.T) {
	cases := []struct {
		name, raw string
		whole     bool // the whole call asks
		unit      int  // otherwise, the unit that asks while the other may allow
	}{
		{"no index", `{"units":[{"decision":"allow","matched_allow":1},{"index":1,"decision":"allow","matched_allow":1}]}`, true, 0},
		{"index out of range", `{"units":[{"index":0,"decision":"allow","matched_allow":1},{"index":2,"decision":"allow","matched_allow":1}]}`, true, 0},
		{"negative index", `{"units":[{"index":-1,"decision":"allow","matched_allow":1},{"index":1,"decision":"allow","matched_allow":1}]}`, true, 0},
		{"duplicate index", `{"units":[{"index":0,"decision":"allow","matched_allow":1},{"index":0,"decision":"allow","matched_allow":1}]}`, true, 0},
		{"too few units", `{"units":[{"index":0,"decision":"allow","matched_allow":1}]}`, true, 0},
		{"too many units", `{"units":[{"index":0,"decision":"allow","matched_allow":1},{"index":1,"decision":"allow","matched_allow":1},{"index":2,"decision":"allow","matched_allow":1}]}`, true, 0},
		{"no units", `{"units":[]}`, true, 0},
		{"units missing", `{}`, true, 0},
		{"units null", `{"units":null}`, true, 0},
		{"unknown decision", `{"units":[{"index":0,"decision":"yes","matched_allow":1},{"index":1,"decision":"allow","matched_allow":1}]}`, false, 0},
		{"deny is not a judge decision", `{"units":[{"index":0,"decision":"allow","matched_allow":1},{"index":1,"decision":"deny","matched_allow":1}]}`, false, 1},
		{"empty decision", `{"units":[{"index":0,"decision":"","matched_allow":1},{"index":1,"decision":"allow","matched_allow":1}]}`, false, 0},
		{"allow without matched_allow", `{"units":[{"index":0,"decision":"allow"},{"index":1,"decision":"allow","matched_allow":1}]}`, false, 0},
		{"allow with null matched_allow", `{"units":[{"index":0,"decision":"allow","matched_allow":null},{"index":1,"decision":"allow","matched_allow":1}]}`, false, 0},
		{"matched_allow zero", `{"units":[{"index":0,"decision":"allow","matched_allow":0},{"index":1,"decision":"allow","matched_allow":1}]}`, false, 0},
		{"matched_allow beyond the card", `{"units":[{"index":0,"decision":"allow","matched_allow":1},{"index":1,"decision":"allow","matched_allow":2}]}`, false, 1},
		{"matched_allow negative", `{"units":[{"index":0,"decision":"allow","matched_allow":-1},{"index":1,"decision":"allow","matched_allow":1}]}`, false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := decide(t, c.raw)
			if err != nil {
				t.Fatalf("valid JSON was not checked: %v", err)
			}
			if res.Allowed {
				t.Fatalf("allowed: %+v", res)
			}
			if len(res.Units) != 2 {
				t.Fatalf("%d unit results", len(res.Units))
			}
			if c.whole {
				for i, u := range res.Units {
					if u.Decision != DecisionAsk || u.Problem == "" || u.MatchedAllow != nil {
						t.Fatalf("unit %d: %+v", i, u)
					}
				}
				return
			}
			if u := res.Units[c.unit]; u.Decision != DecisionAsk || u.Problem == "" || u.MatchedAllow != nil {
				t.Fatalf("unit %d: %+v", c.unit, u)
			}
			if other := res.Units[1-c.unit]; other.Decision != DecisionAllow {
				t.Fatalf("valid unit %d did not keep its allow: %+v", 1-c.unit, other)
			}
		})
	}
}

func TestMalformedJSONIsAnError(t *testing.T) {
	for _, raw := range []string{`{`, `"allow"`, `{"units":"all"}`, `{"units":[{"index":"0"}]}`, ``} {
		res, err := decide(t, raw)
		if err == nil {
			t.Errorf("%q: no error (%+v)", raw, res)
		}
		if res.Allowed {
			t.Errorf("%q: allowed", raw)
		}
	}
}

func TestCallerErrorIsAnError(t *testing.T) {
	j := &Judge{Caller: fakeCaller{err: errors.New("timeout")}}
	res, err := j.Decide(context.Background(), twoUnits())
	if err == nil || res.Allowed {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestAllowNeedsACard(t *testing.T) {
	in := Input{Units: []UnitInput{{Unit: shell.Unit{Key: "x"}}}}
	one := 1
	idx := 0
	res := Check(&Output{Units: []UnitDecision{{Index: &idx, Decision: DecisionAllow, MatchedAllow: &one}}}, in)
	if res.Allowed || res.Units[0].Decision != DecisionAsk {
		t.Fatalf("%+v", res)
	}
	res = Check(nil, in)
	if res.Allowed || res.Units[0].Problem == "" {
		t.Fatalf("%+v", res)
	}
	if res := Check(&Output{}, Input{}); res.Allowed {
		t.Fatal("a call without units was allowed")
	}
}
