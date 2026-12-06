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
	judge    *store.JudgeRecord
	errs     []error
}

// judgeCall says whether decide calls the judge.
type judgeCall int

const (
	// judgeSkip stops where the judge would be called.
	judgeSkip judgeCall = iota
	// judgeByMode calls it unless the mode is record, as the hook does.
	judgeByMode
	// judgeAlways calls it in every mode and reports a backend that cannot
	// run as an error, without the daily notice in state.json.
	judgeAlways
)

// Evaluation is what the judging flow decides for a call, with every hard
// rule that matched and, when the judge was called, its answer.
type Evaluation struct {
	Units    []shell.Unit
	Decision string
	Reason   string
	Builtin  []hard.Match
	Config   []hard.Match
	Judge    *store.JudgeRecord
	Errs     []error
}

// Evaluate runs the judging flow without recording anything. Without
// withJudge a call that would reach the judge reports ReasonJudge; with it
// the judge is called in every mode, with no user messages, and Decision and
// Reason are still what the hook would return in the configured mode.
func (a *App) Evaluate(ctx context.Context, in *PermissionRequest, withJudge bool) Evaluation {
	call := judgeSkip
	if withJudge {
		call = judgeAlways
	}
	v := a.decide(ctx, in, FindProject(in.Cwd), call, nil)
	return Evaluation{Units: v.units, Decision: decisionName(v.decision), Reason: v.reason, Builtin: v.builtin, Config: v.config, Judge: v.judge, Errs: v.errs}
}

// decide runs the judging flow of spec §6 for in; call says whether it
// reaches the judge.
func (a *App) decide(ctx context.Context, in *PermissionRequest, proj Project, call judgeCall, userMessages []string) verdict {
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
	for _, u := range nc.Units {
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

	// Step 4: record mode never calls the judge, except for judgeAlways.
	record := a.Config.Mode == config.ModeRecord
	if record && call != judgeAlways {
		v.reason = store.ReasonRecord
		return v
	}
	if call == judgeSkip {
		v.reason = ReasonJudge
		return v
	}

	// Step 5: one judge call for all units.
	caller, err := a.newCaller()
	if err != nil {
		v.reason = store.ReasonRecord
		if call != judgeAlways && (errors.Is(err, backend.ErrNoAPIKey) || errors.Is(err, backend.ErrNoClaude)) {
			if due, serr := backend.NoKeyNoticeDue(a.Dir, a.Now()); serr != nil || due {
				v.errs = append(v.errs, fmt.Errorf("%w; %s behaves like record", err, a.Config.Mode))
			}
		} else {
			v.errs = append(v.errs, err)
		}
		return v
	}
	j := &judge.Judge{Caller: caller, Limits: judge.Limits{Messages: a.Config.Context.UserMessages, MaxChars: judge.MaxMessageChars}}
	input := judge.Input{ToolName: in.ToolName, Command: nc.Command, Units: judged, Cwd: in.Cwd, ProjectRoot: a.hardEnv(in, proj).ProjectRoot, Branch: proj.Branch, UserMessages: userMessages}
	start := a.Now()
	res, err := j.Decide(ctx, input)
	rec := &store.JudgeRecord{Model: a.Config.Judge.Model, LatencyMS: a.Now().Sub(start).Milliseconds()}
	v.judge = rec
	if err != nil {
		rec.Error = err.Error()
		v.reason = store.ReasonJudgeError
		return v
	}
	rec.Allowed = res.Allowed
	for i, ur := range res.Units {
		rec.Units = append(rec.Units, store.JudgeUnit{Key: judged[i].Unit.Key, Decision: ur.Decision, MatchedAllow: ur.MatchedAllow, Reason: ur.Reason, Problem: ur.Problem})
	}
	switch {
	case record:
		v.reason = store.ReasonRecord
	case !res.Allowed:
		v.reason = store.ReasonJudgeAsk
	case a.Config.Mode == config.ModeEnforce:
		v.reason = store.ReasonJudgeAllow
		v.decision = &Decision{Behavior: BehaviorAllow}
	default:
		v.reason = store.ReasonShadowAllow
	}
	return v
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
	return hard.Env{Home: a.Home, ProjectRoot: root, DataDir: a.Dir.Root, TmpDir: a.TmpDir}
}

func decisionName(d *Decision) string {
	if d == nil {
		return store.DecisionFallthrough
	}
	return d.Behavior
}
