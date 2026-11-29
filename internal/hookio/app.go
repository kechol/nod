package hookio

import (
	"context"
	"fmt"
	"time"

	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/store"
)

// App is nod's Handler over one data directory.
type App struct {
	Dir    *store.Dir
	Config *config.Config
	Now    func() time.Time
	// Home and TmpDir come from the hook's environment, which is the
	// environment Claude Code runs commands in.
	Home      string
	TmpDir    string
	CDPATHSet bool
	// NewCaller returns the judge's model caller, or judge.ErrNoAPIKey when
	// no API key is available. nil behaves like a missing key.
	NewCaller func(model string, timeout time.Duration) (judge.Caller, error)
	// LogError receives errors that do not stop the request, such as an
	// unreadable card.
	LogError func(error)
}

// PermissionRequest decides a request, records it and, on fallthrough,
// creates its pending.
func (a *App) PermissionRequest(ctx context.Context, in *PermissionRequest) (*Decision, error) {
	now := a.Now()
	proj := FindProject(in.Cwd)
	v := a.decide(ctx, in, proj, true)
	for _, err := range v.errs {
		if a.LogError != nil {
			a.LogError(err)
		}
	}
	req := &store.Request{
		Type:                  store.TypeRequest,
		ID:                    store.NewID(now),
		TS:                    store.FormatTime(now),
		SessionID:             in.SessionID,
		Cwd:                   in.Cwd,
		Repo:                  proj.Root,
		Branch:                proj.Branch,
		PermissionMode:        in.PermissionMode,
		ToolName:              in.ToolName,
		ToolInput:             in.ToolInput,
		Units:                 v.units,
		Decision:              decisionName(v.decision),
		Reason:                v.reason,
		MissingCards:          v.missing,
		Judge:                 v.judge,
		Mode:                  a.Config.Mode,
		PermissionSuggestions: in.PermissionSuggestions,
	}
	if in.AgentID != "" {
		id := in.AgentID
		req.AgentID = &id
	}
	if err := a.Dir.AppendEvent(now, req); err != nil {
		return nil, fmt.Errorf("record request: %w", err)
	}
	if v.decision != nil {
		return v.decision, nil
	}
	if err := a.createPending(now, in, req); err != nil {
		return nil, err
	}
	return nil, nil
}

// createPending stores the pending of a fallthrough request. An earlier
// pending with the same hash in the session is closed as unknown.
func (a *App) createPending(now time.Time, in *PermissionRequest, req *store.Request) error {
	hash, err := store.InputHash(in.ToolName, in.ToolInput)
	if err != nil {
		return err
	}
	replaced, err := a.Dir.PutPending(in.SessionID, hash, &store.Pending{
		RequestID: req.ID,
		TS:        req.TS,
		AgentID:   req.AgentID,
		ToolName:  req.ToolName,
		Units:     req.Units,
		Reason:    req.Reason,
	})
	if replaced != nil {
		if oerr := a.recordOutcome(now, replaced, store.OutcomeUnknown, store.SourceReplaced); oerr != nil && err == nil {
			err = oerr
		}
	}
	if err != nil {
		return fmt.Errorf("create pending: %w", err)
	}
	return nil
}

func (a *App) recordOutcome(now time.Time, p *store.Pending, outcome, source string) error {
	ev := &store.Outcome{
		Type:      store.TypeOutcome,
		ID:        store.NewID(now),
		RequestID: p.RequestID,
		TS:        store.FormatTime(now),
		Outcome:   outcome,
		Source:    source,
	}
	if err := a.Dir.AppendEvent(now, ev); err != nil {
		return fmt.Errorf("record outcome: %w", err)
	}
	return nil
}

// PostToolUse settles the pending with the same hash in the session as
// user_allowed. A failed tool run still means the user allowed it.
func (a *App) PostToolUse(ctx context.Context, in *PostToolUse) error {
	hash, err := store.InputHash(in.ToolName, in.ToolInput)
	if err != nil {
		return err
	}
	p, err := a.Dir.TakePending(in.SessionID, hash)
	if err != nil || p == nil {
		return err
	}
	return a.recordOutcome(a.Now(), p, store.OutcomeUserAllowed, store.SourcePostToolUse)
}

// Stop is accepted and ignored: transcript matching (spec §7.2) is not
// implemented.
func (a *App) Stop(ctx context.Context, in *Stop) error { return nil }

// SessionEnd is accepted and ignored: pending cleanup at SessionEnd is not
// implemented.
func (a *App) SessionEnd(ctx context.Context, in *SessionEnd) error { return nil }
