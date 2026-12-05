package hookio

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/kechol/nod/internal/card"
	"github.com/kechol/nod/internal/judge"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// Fallthrough reasons set by the judging flow in addition to the normalize
// reasons.
const (
	ReasonPlanMode    = "plan_mode"
	ReasonTrivial     = "trivial"
	ReasonRecord      = "record"
	ReasonShadowAllow = "shadow_allow"
	ReasonJudgeAsk    = "judge_ask"
	ReasonJudgeError  = "judge_error"
	// ReasonJudge is reported by Evaluate for a call that would go to the
	// judge; the hook itself never records it.
	ReasonJudge = "judge"
	// ReasonJudgeAllow is the reason of an automatic allow in enforce mode.
	ReasonJudgeAllow = "judge_allow"
)

// HardReason is the reason recorded for a hard rule match.
func HardReason(rule string) string { return "hard:" + rule }

// NoCardReason is the reason recorded when a key has no card.
func NoCardReason(key string) string { return "no_card:" + key }

// CardAskReason is the reason recorded when a card has no allow rule.
func CardAskReason(key string) string { return "card_ask:" + key }

// verdict is the outcome of the judging flow for one request.
type verdict struct {
	decision *Decision
	reason   string
	units    []shell.Unit
	builtin  []hard.Match
	config   []hard.ConfigMatch
	command  string
	missing  []string
	judge    *store.JudgeRecord
	errs     []error
}

// Evaluation is what the judging flow decides for a call, with every hard
// rule that matched.
type Evaluation struct {
	Units    []shell.Unit
	Decision string
	Reason   string
	Builtin  []hard.Match
	Config   []hard.ConfigMatch
}

// Evaluate runs the judging flow without recording anything and without
// calling the judge: a call that would reach it reports ReasonJudge.
func (a *App) Evaluate(in *PermissionRequest) Evaluation {
	v := a.decide(context.Background(), in, FindProject(in.Cwd), false, nil)
	return Evaluation{Units: v.units, Decision: decisionName(v.decision), Reason: v.reason, Builtin: v.builtin, Config: v.config}
}

// decide runs the judging flow of spec §6 for in. With callJudge false it
// stops where the judge would be called.
func (a *App) decide(ctx context.Context, in *PermissionRequest, proj Project, callJudge bool, userMessages []string) verdict {
	if in.PermissionMode == "plan" {
		return verdict{reason: ReasonPlanMode}
	}
	parser := &shell.Parser{Keys: a.Config.KeyTable(), CDPATHSet: a.CDPATHSet}
	call, err := normalize.Normalize(in.ToolName, in.ToolInput, in.Cwd, parser)
	if err != nil {
		var f *normalize.Fallthrough
		if errors.As(err, &f) {
			return verdict{reason: f.Reason}
		}
		return verdict{reason: normalize.ReasonInvalidInput}
	}
	v := verdict{units: call.Units, command: call.Command}

	var builtin []hard.Match
	if in.ToolName == "Bash" {
		env := a.hardEnv(in, proj)
		builtin = append(hard.Check(call.Units, env), hard.CheckCommand(call.Command, env)...)
	}
	configured := hard.CheckConfig(call.Units, call.Command, a.Config.HardRules())
	v.builtin, v.config = builtin, configured
	if len(configured) > 0 && configured[0].Deny {
		v.reason = HardReason(configured[0].Rule)
		if a.Config.Mode == config.ModeEnforce {
			v.decision = &Decision{Behavior: BehaviorDeny, Message: configured[0].Message}
		}
		return v
	}
	if len(builtin) > 0 {
		v.reason = HardReason(builtin[0].Rule)
		return v
	}
	if len(configured) > 0 {
		v.reason = HardReason(configured[0].Rule)
		return v
	}

	// Step 3: every non-trivial unit needs a card with an allow rule.
	cards := &card.Store{Root: a.Dir.Root}
	var judged []judge.UnitInput
	cardAsk := ""
	for _, u := range call.Units {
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
		v.reason = NoCardReason(v.missing[0])
		return v
	case cardAsk != "":
		v.reason = CardAskReason(cardAsk)
		return v
	case len(judged) == 0:
		v.reason = ReasonTrivial
		return v
	}

	// Step 4: record mode never calls the judge.
	if a.Config.Mode == config.ModeRecord {
		v.reason = ReasonRecord
		return v
	}
	if !callJudge {
		v.reason = ReasonJudge
		return v
	}

	// Step 5: one judge call for all units.
	caller, err := a.newCaller()
	if err != nil {
		v.reason = ReasonRecord
		if errors.Is(err, judge.ErrNoAPIKey) || errors.Is(err, judge.ErrNoClaude) {
			if due, serr := judge.NoKeyNoticeDue(a.Dir, a.Now()); serr != nil || due {
				v.errs = append(v.errs, fmt.Errorf("%w; %s behaves like record", err, a.Config.Mode))
			}
		} else {
			v.errs = append(v.errs, err)
		}
		return v
	}
	j := &judge.Judge{Caller: caller, Limits: judge.Limits{Messages: a.Config.Context.UserMessages, MaxChars: a.Config.Context.MaxChars}}
	input := judge.Input{ToolName: in.ToolName, Command: call.Command, Units: judged, Cwd: in.Cwd, ProjectRoot: a.hardEnv(in, proj).ProjectRoot, Branch: proj.Branch, UserMessages: userMessages}
	start := a.Now()
	res, err := j.Decide(ctx, input)
	rec := &store.JudgeRecord{Model: a.Config.Judge.Model, LatencyMS: a.Now().Sub(start).Milliseconds()}
	v.judge = rec
	if err != nil {
		rec.Error = err.Error()
		v.reason = ReasonJudgeError
		return v
	}
	rec.Allowed = res.Allowed
	for i, ur := range res.Units {
		rec.Units = append(rec.Units, store.JudgeUnit{Key: judged[i].Unit.Key, Decision: ur.Decision, MatchedAllow: ur.MatchedAllow, Reason: ur.Reason, Problem: ur.Problem})
	}
	switch {
	case !res.Allowed:
		v.reason = ReasonJudgeAsk
	case a.Config.Mode == config.ModeEnforce:
		v.reason = ReasonJudgeAllow
		v.decision = &Decision{Behavior: BehaviorAllow}
	default:
		v.reason = ReasonShadowAllow
	}
	return v
}

func (a *App) newCaller() (judge.Caller, error) {
	if a.NewCaller == nil {
		return nil, judge.ErrNoAPIKey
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
