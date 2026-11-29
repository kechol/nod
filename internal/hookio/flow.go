package hookio

import (
	"errors"
	"path/filepath"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/hard"
	"github.com/kechol/nod/internal/normalize"
	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// Fallthrough reasons set by the judging flow in addition to the normalize
// reasons.
const (
	ReasonPlanMode = "plan_mode"
	ReasonTrivial  = "trivial"
	ReasonRecord   = "record"
)

// HardReason is the reason recorded for a hard rule match.
func HardReason(rule string) string { return "hard:" + rule }

// NoCardReason is the reason recorded when a key has no card.
func NoCardReason(key string) string { return "no_card:" + key }

// outcome of the judging flow for one request.
type verdict struct {
	decision *Decision
	reason   string
	units    []shell.Unit
}

// decide runs spec §6 steps 0 to 3 for in.
func (a *App) decide(in *PermissionRequest, proj Project) verdict {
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
	v := verdict{units: call.Units}

	var builtin []hard.Match
	if in.ToolName == "Bash" {
		builtin = hard.Check(call.Units, a.hardEnv(in, proj))
	}
	configured := hard.CheckConfig(call.Units, call.Command, a.Config.HardRules())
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

	trivialOnly := true
	for _, u := range call.Units {
		if shell.IsTrivial(u) {
			continue
		}
		trivialOnly = false
		// Cards do not exist yet, so every non-trivial key falls through.
		v.reason = NoCardReason(u.Key)
		return v
	}
	if trivialOnly {
		v.reason = ReasonTrivial
	}
	return v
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
