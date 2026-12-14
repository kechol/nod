package hookio

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/judge"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// ReasonJudge is reported by Evaluate for a call that would go to the judge;
// the hook itself never records it.
const ReasonJudge = "judge"

// verdict is the outcome of the judging flow for one request.
type verdict struct {
	decision *Decision
	reason   string
	units    []shell.Unit
	builtin  []hard.Match
	config   []hard.Match
	command  string
	missing  []string
	judged   []judge.UnitInput
	// judgedAt is the index in units of each judged unit.
	judgedAt []int
	facts    []store.Fact
	judge    *store.JudgeRecord
	errs     []error
}

// Evaluation is what the judging flow decides for a call, with every hard
// rule that matched and, when the judge was called, its answer.
type Evaluation struct {
	Units    []shell.Unit
	Decision string
	Reason   string
	Builtin  []hard.Match
	Config   []hard.Match
	Facts    []store.Fact
	Judge    *store.JudgeRecord
	Errs     []error
}

// Evaluate runs the judging flow without recording anything. Without
// withJudge a call that would reach the judge reports ReasonJudge and no
// facts, since facts may run git (D-084); with it the judge is called in
// every mode, with no user messages, and Decision and Reason are still what
// the hook would return in the configured mode.
func (a *App) Evaluate(ctx context.Context, in *PermissionRequest, withJudge bool) Evaluation {
	proj := FindProject(in.Cwd)
	v := a.decide(in, proj)
	if v.reason == ReasonJudge {
		switch {
		case withJudge:
			a.addFacts(&v, in, proj)
			if err := a.callJudge(ctx, &v, in, proj, nil); err != nil {
				v.errs = append(v.errs, err)
			}
			a.settleJudge(&v)
		case a.Config.Mode == config.ModeRecord:
			a.settleJudge(&v)
		}
	}
	return Evaluation{Units: v.units, Decision: decisionName(v.decision), Reason: v.reason, Builtin: v.builtin, Config: v.config, Facts: v.facts, Judge: v.judge, Errs: v.errs}
}

// hookVerdict runs the judging flow of spec §6 for in as the hook does:
// record mode never calls the judge.
func (a *App) hookVerdict(ctx context.Context, in *PermissionRequest, proj Project, userMessages []string) verdict {
	v := a.decide(in, proj)
	if v.reason != ReasonJudge {
		return v
	}
	if a.Config.Mode != config.ModeRecord {
		a.addFacts(&v, in, proj)
		err := a.callJudge(ctx, &v, in, proj, userMessages)
		switch {
		case errors.Is(err, backend.ErrNoAPIKey) || errors.Is(err, backend.ErrNoClaude):
			if due, serr := backend.NoKeyNoticeDue(a.Dir, a.Now()); serr != nil || due {
				v.errs = append(v.errs, fmt.Errorf("%w; %s behaves like record", err, a.Config.Mode))
			}
		case err != nil:
			v.errs = append(v.errs, err)
		}
	}
	a.settleJudge(&v)
	return v
}

// decide runs steps 1 to 3 of the judging flow for in. A call that needs the
// judge comes back with ReasonJudge and the units to judge.
func (a *App) decide(in *PermissionRequest, proj Project) verdict {
	if in.PermissionMode == "plan" {
		return verdict{reason: store.ReasonPlanMode}
	}
	parser := &shell.Parser{Keys: a.Config.KeyTable(), CDPATHSet: a.CDPATHSet}
	nc, err := normalize.Normalize(in.ToolName, in.ToolInput, in.Cwd, parser)
	if err != nil {
		var f *normalize.Fallthrough
		if errors.As(err, &f) {
			return verdict{reason: f.Reason}
		}
		return verdict{reason: normalize.ReasonInvalidInput}
	}
	v := verdict{units: nc.Units, command: nc.Command}

	var builtin []hard.Match
	if in.ToolName == "Bash" {
		env := a.hardEnv(in, proj)
		builtin = append(hard.Check(nc.Units, env), hard.CheckCommand(nc.Command, env)...)
	}
	configured := hard.CheckConfig(nc.Units, nc.Command, a.Config.HardRules())
	v.builtin, v.config = builtin, configured
	if len(builtin) > 0 {
		v.reason = store.HardReason(builtin[0].Rule)
		return v
	}
	if len(configured) > 0 {
		v.reason = store.HardReason(configured[0].Rule)
		return v
	}

	// Step 3: every non-trivial unit needs a card with an allow rule.
	cards := &card.Store{Root: a.Dir.Root}
	var judged []judge.UnitInput
	cardAsk := ""
	var judgedAt []int
	for i, u := range nc.Units {
		if shell.IsTrivial(u) {
			continue
		}
		c, err := cards.Load(u.Key)
		if err != nil {
			v.errs = append(v.errs, err)
		}
		if c == nil {
			if !slices.Contains(v.missing, u.Key) {
				v.missing = append(v.missing, u.Key)
			}
			continue
		}
		if c.AlwaysAsk() && cardAsk == "" {
			cardAsk = u.Key
		}
		judged = append(judged, judge.UnitInput{Unit: u, Card: c})
		judgedAt = append(judgedAt, i)
	}
	switch {
	case len(v.missing) > 0:
		v.reason = store.NoCardReason(v.missing[0])
		return v
	case cardAsk != "":
		v.reason = store.CardAskReason(cardAsk)
		return v
	case len(judged) == 0:
		v.reason = store.ReasonTrivial
		return v
	}

	v.judged, v.judgedAt = judged, judgedAt
	v.reason = ReasonJudge
	return v
}

// addFacts computes the facts of a Bash call that goes to the judge and
// gives each judged unit its own (D-080).
func (a *App) addFacts(v *verdict, in *PermissionRequest, proj Project) {
	if in.ToolName != "Bash" {
		return
	}
	v.facts = hard.Facts(v.units, a.hardEnv(in, proj))
	if len(v.judgedAt) > 0 {
		earlier, err := a.earlierAllowed(in)
		if err != nil {
			v.errs = append(v.errs, err)
		}
		for j, i := range v.judgedAt {
			u := v.units[i]
			v.facts = append(v.facts, hard.Unfamiliar(i, u, slices.Concat(earlier[u.Key], a.exampleUnits(v.judged[j].Card, u.Key, in.Cwd)))...)
		}
	}
	for j, i := range v.judgedAt {
		for _, f := range v.facts {
			if f.Unit == i {
				v.judged[j].Facts = append(v.judged[j].Facts, f)
			}
		}
	}
}

// recentEventBudget bounds how much of the event log the judge path reads
// for earlier allowed requests (D-086).
const recentEventBudget = 8 << 20

// earlierAllowed returns, by key, the units of recent requests the user
// allowed and the judge had not (D-086).
func (a *App) earlierAllowed(in *PermissionRequest) (map[string][]shell.Unit, error) {
	evs, err := a.Dir.RecentEvents(recentEventBudget)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*store.Request, len(evs.Requests))
	for _, r := range evs.Requests {
		byID[r.ID] = r
	}
	out := map[string][]shell.Unit{}
	for _, o := range evs.OutcomeList {
		r := byID[o.RequestID]
		if o.Outcome != store.OutcomeUserAllowed || r == nil || r.ToolName != in.ToolName || r.Judge != nil && r.Judge.Allowed {
			continue
		}
		for _, u := range r.Units {
			out[u.Key] = append(out[u.Key], u)
		}
	}
	return out, nil
}

// exampleUnits returns the units of key in the allow examples the user gave
// c, read as the hook reads a command. An example that no longer parses is
// left out.
func (a *App) exampleUnits(c *card.Card, key, cwd string) []shell.Unit {
	if c == nil {
		return nil
	}
	parser := &shell.Parser{Keys: a.Config.KeyTable(), CDPATHSet: a.CDPATHSet}
	var out []shell.Unit
	for _, e := range c.Examples {
		if e.Decision != card.DecisionAllow || e.By != card.ByUser {
			continue
		}
		units, err := parser.Parse(e.Cmd, cwd)
		if err != nil {
			continue
		}
		for _, u := range units {
			if u.Key == key {
				out = append(out, u)
			}
		}
	}
	return out
}

// callJudge makes the one judge call for all units of v (step 5) and records
// its answer, or its failure, in v.judge. An error means the backend could
// not run and v.judge stays nil.
func (a *App) callJudge(ctx context.Context, v *verdict, in *PermissionRequest, proj Project, userMessages []string) error {
	caller, err := a.newCaller()
	if err != nil {
		return err
	}
	j := &judge.Judge{Caller: caller, Limits: judge.Limits{Messages: a.Config.Context.UserMessages, MaxChars: judge.MaxMessageChars}}
	input := judge.Input{ToolName: in.ToolName, Command: v.command, Units: v.judged, Cwd: in.Cwd, ProjectRoot: a.hardEnv(in, proj).ProjectRoot, Branch: proj.Branch, UserMessages: userMessages}
	start := a.Now()
	res, err := j.Decide(ctx, input)
	rec := &store.JudgeRecord{Model: a.Config.Judge.Model, LatencyMS: a.Now().Sub(start).Milliseconds()}
	v.judge = rec
	if err != nil {
		rec.Error = err.Error()
		return nil
	}
	rec.Allowed = res.Allowed
	for i, ur := range res.Units {
		rec.Units = append(rec.Units, store.JudgeUnit{Key: v.judged[i].Unit.Key, Decision: ur.Decision, MatchedAllow: ur.MatchedAllow, Reason: ur.Reason, Problem: ur.Problem})
	}
	return nil
}

// settleJudge sets the result of a call that reached the judge from the mode
// and the judge's answer: record mode, or no answer because the backend could
// not run, behaves like record, and only enforce turns an allow into one.
func (a *App) settleJudge(v *verdict) {
	switch {
	case a.Config.Mode == config.ModeRecord || v.judge == nil:
		v.reason = store.ReasonRecord
	case v.judge.Error != "":
		v.reason = store.ReasonJudgeError
	case !v.judge.Allowed:
		v.reason = store.ReasonJudgeAsk
	case a.Config.Mode == config.ModeEnforce:
		v.reason = store.ReasonJudgeAllow
		v.decision = &Decision{Behavior: BehaviorAllow}
	default:
		v.reason = store.ReasonShadowAllow
	}
}

func (a *App) newCaller() (backend.Caller, error) {
	if a.NewCaller == nil {
		return nil, backend.ErrNoAPIKey
	}
	return a.NewCaller(a.Config.Backend, a.Config.Judge.Model, time.Duration(a.Config.Judge.TimeoutMS)*time.Millisecond)
}

func (a *App) hardEnv(in *PermissionRequest, proj Project) hard.Env {
	root := proj.Root
	if root == "" {
		root = in.Cwd
	}
	if root != "" && !filepath.IsAbs(root) {
		root = ""
	}
	return hard.Env{Home: a.Home, ProjectRoot: root, DataDirs: append([]string{a.Dir.Root}, store.DataRoots(a.Home)...), TmpDir: a.TmpDir, Path: a.Path}
}

func decisionName(d *Decision) string {
	if d == nil {
		return store.DecisionFallthrough
	}
	return d.Behavior
}
