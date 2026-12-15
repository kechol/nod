package hookio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/kechol/nod/internal/card"

	"github.com/kechol/nod/internal/backend"
	"github.com/kechol/nod/internal/config"
	"github.com/kechol/nod/internal/judge"
	"github.com/kechol/nod/internal/store"
	"github.com/kechol/nod/internal/transcript"
)

// App is nod's Handler over one data directory.
type App struct {
	// Agent is the agent the hook input comes from, store.AgentClaude (also
	// for "") or store.AgentCodex (D-099).
	Agent  string
	Dir    *store.Dir
	Config *config.Config
	Now    func() time.Time
	// Home and TmpDir come from the hook's environment, which is the
	// environment the agent runs commands in.
	Home      string
	TmpDir    string
	Path      string
	CDPATHSet bool
	// NewCaller returns the judge's model caller for backend, or
	// backend.ErrNoAPIKey or backend.ErrNoClaude when that backend cannot run.
	// nil behaves like a missing key.
	NewCaller func(backend, model string, timeout time.Duration) (backend.Caller, error)
	// LogError receives errors that do not stop the request, such as an
	// unreadable card.
	LogError func(error)
}

// PermissionRequest decides a request, records it and, on fallthrough,
// creates its pending.
func (a *App) PermissionRequest(ctx context.Context, in *PermissionRequest) (*Decision, error) {
	now := a.Now()
	a.expire(now)
	in.ToolInput = a.toolInput(in.ToolName, in.ToolInput)
	proj := FindProject(in.Cwd)
	userMessages := transcript.UserMessages
	if a.Agent == store.AgentCodex {
		userMessages = transcript.CodexUserMessages
	}
	msgs, err := userMessages(in.TranscriptPath, a.Config.Context.UserMessages, judge.MaxMessageChars)
	if err != nil {
		a.logError(fmt.Errorf("read user messages: %w", err))
	}
	v := a.hookVerdict(ctx, in, proj, msgs)
	for _, err := range v.errs {
		a.logError(err)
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
		UserContext:           msgs,
		Units:                 v.units,
		Decision:              decisionName(v.decision),
		Reason:                v.reason,
		MissingCards:          v.missing,
		Judge:                 v.judge,
		Facts:                 v.facts,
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
	if err := a.createPending(now, in, req, v.command); err != nil {
		return nil, err
	}
	return nil, nil
}

// createPending stores the pending of a fallthrough request. An earlier
// pending with the same hash in the session is closed as unknown.
func (a *App) createPending(now time.Time, in *PermissionRequest, req *store.Request, command string) error {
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
		Command:   command,
		Keys:      req.AttributedKeys(),
		Context:   req.LastUserContext(),
		ToolInput: in.ToolInput,
	})
	if replaced != nil {
		if oerr := a.SettleOutcome(now, replaced, store.OutcomeUnknown, store.SourceReplaced, ""); oerr != nil && err == nil {
			err = oerr
		}
	}
	if err != nil {
		return fmt.Errorf("create pending: %w", err)
	}
	return nil
}

// SettleOutcome records the outcome of the request behind p. A user_denied
// outcome with reason text also adds a decision: ask example to the card of
// every attributed key that has a card (spec §7.2; a tightening change, so it
// applies without review).
func (a *App) SettleOutcome(now time.Time, p *store.Pending, outcome, source, denyReason string) error {
	ev := &store.Outcome{
		Type:      store.TypeOutcome,
		ID:        store.NewID(now),
		RequestID: p.RequestID,
		TS:        store.FormatTime(now),
		Outcome:   outcome,
		Source:    source,
	}
	if denyReason != "" {
		r := denyReason
		ev.DenyReason = &r
	}
	if err := a.Dir.AppendEvent(now, ev); err != nil {
		return fmt.Errorf("record outcome: %w", err)
	}
	if outcome != store.OutcomeUserDenied || strings.TrimSpace(denyReason) == "" {
		return nil
	}
	if p.Command == "" {
		return nil
	}
	cards := &card.Store{Root: a.Dir.Root, Now: func() time.Time { return now }}
	if _, _, err := cards.AddAskExample(p.Keys, p.Command, p.Context, denyReason, card.ByUser); err != nil {
		return fmt.Errorf("add the denial: %w", err)
	}
	return nil
}

// PostToolUse settles the pending with the same hash in the session as
// user_allowed. A failed tool run still means the user allowed it. A Codex
// pending whose turn the user is not shown to answer closes as unknown.
func (a *App) PostToolUse(ctx context.Context, in *PostToolUse) error {
	a.expire(a.Now())
	hash, err := store.InputHash(in.ToolName, a.toolInput(in.ToolName, in.ToolInput))
	if err != nil {
		return err
	}
	p, err := a.Dir.TakePending(in.SessionID, hash)
	if err != nil || p == nil {
		return err
	}
	// A Codex call ran on the user's answer only if the rollout shows that
	// the user, not Codex's automatic review, answers the turn (D-099).
	if a.Agent == store.AgentCodex {
		user, err := transcript.CodexUserAnswers(in.TranscriptPath, in.TurnID)
		if err != nil {
			a.logError(fmt.Errorf("read rollout: %w", err))
		}
		if !user {
			return a.SettleOutcome(a.Now(), p, store.OutcomeUnknown, store.SourcePostToolUse, "")
		}
	}
	return a.SettleOutcome(a.Now(), p, store.OutcomeUserAllowed, store.SourcePostToolUse, "")
}

// Stop settles the session's remaining pending from the transcript (spec
// §7.2): a normal tool_result is user_allowed, a rejection user_denied with
// its reason text. A subagent's pending is looked up in the subagent's own
// transcript. A pending the transcript does not settle is closed as unknown
// when it came from the main conversation, so that it can never match a
// later, unrelated run; one from a subagent is kept, since the subagent may
// still be running.
func (a *App) Stop(ctx context.Context, in *Stop) error {
	now := a.Now()
	a.expire(now)
	entries, err := a.Dir.ListPending(in.SessionID)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		p := e.Pending
		if p == nil {
			continue // left to expire
		}
		answer, reason, err := a.findAnswer(in.TranscriptPath, p)
		if err != nil {
			errs = append(errs, fmt.Errorf("read transcript: %w", err))
			answer = transcript.NotFound
		}
		outcome, source := "", ""
		switch {
		case answer == transcript.Allowed:
			outcome, source = store.OutcomeUserAllowed, store.SourceTranscript
		case answer == transcript.Denied:
			outcome, source = store.OutcomeUserDenied, store.SourceTranscript
		case p.AgentID == nil:
			outcome, source = store.OutcomeUnknown, store.SourceStop
		default:
			continue
		}
		taken, err := a.Dir.TakePending(e.SessionID, e.Hash)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if taken == nil {
			continue // settled meanwhile by PostToolUse
		}
		if err := a.SettleOutcome(now, taken, outcome, source, reason); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// findAnswer reads how the user answered p from the transcript at path: for
// Claude Code, the main conversation's or its subagent's (spec §7.2); for
// Codex, the rollout, where only a Bash command that ran settles anything.
func (a *App) findAnswer(path string, p *store.Pending) (transcript.Answer, string, error) {
	if a.Agent == store.AgentCodex {
		var in struct {
			Command string `json:"command"`
		}
		asked, err := time.Parse(time.RFC3339Nano, p.TS)
		if p.ToolName != "Bash" || err != nil || json.Unmarshal(p.ToolInput, &in) != nil {
			return transcript.NotFound, "", nil
		}
		answer, err := transcript.CodexFind(path, in.Command, asked)
		return answer, "", err
	}
	if p.AgentID != nil {
		path = transcript.SubagentPath(path, *p.AgentID)
	}
	answer, reason, err := transcript.Find(path, p.ToolName, p.ToolInput, func(b []byte) ([]byte, error) {
		return store.CanonicalJSON(json.RawMessage(b))
	})
	// A subagent may not have written its transcript yet.
	if err != nil && p.AgentID != nil && (path == "" || errors.Is(err, fs.ErrNotExist)) {
		err = nil
	}
	return answer, reason, err
}

// toolInput returns the tool_input nod works with. Codex adds description,
// the model's own words for why it asks, to a Bash call's PermissionRequest
// and not to its PostToolUse, so it is removed before anything hashes,
// records or judges the input (spec §4.2, §12.2 C2; P5). An MCP tool's
// description argument is the tool's own and stays.
func (a *App) toolInput(tool string, in json.RawMessage) json.RawMessage {
	if a.Agent != store.AgentCodex || tool != "Bash" {
		return in
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(in, &fields); err != nil {
		return in
	}
	if _, ok := fields["description"]; !ok {
		return in
	}
	delete(fields, "description")
	out, err := json.Marshal(fields)
	if err != nil {
		return in
	}
	return out
}

// SessionEnd discards old pending and, once a local day, old event files.
func (a *App) SessionEnd(ctx context.Context, in *SessionEnd) error {
	now := a.Now()
	a.expire(now)
	a.removeOldEvents(now)
	if err := a.Dir.RemoveEmptyPendingDirs(); err != nil {
		a.logError(err)
	}
	return nil
}

// removeOldEvents applies retention_days (D-059) at most once a local day;
// failures are logged and never stop the hook.
func (a *App) removeOldEvents(now time.Time) {
	if a.Config.RetentionDays <= 0 {
		return
	}
	today := now.Local().Format("2006-01-02")
	due := false
	err := a.Dir.UpdateState(func(s *store.State) error {
		due = s.RetentionOn != today
		s.RetentionOn = today
		return nil
	})
	if err != nil {
		a.logError(err)
		return
	}
	if due {
		if _, err := a.Dir.RemoveOldEvents(now, a.Config.RetentionDays); err != nil {
			a.logError(err)
		}
	}
}

// pendingTTL is how long a pending waits for its outcome.
const pendingTTL = 24 * time.Hour

// expire discards every pending older than pendingTTL as unknown
// (spec §7.2). It runs at SessionEnd and on every later hook run; failures
// are logged and never stop the hook.
func (a *App) expire(now time.Time) {
	entries, err := a.Dir.ListPending("")
	if err != nil {
		a.logError(err)
		return
	}
	for _, e := range entries {
		ts := e.ModTime
		if e.Pending != nil {
			// An unparsable time is the zero time, which expires at once.
			ts, _ = time.Parse(time.RFC3339Nano, e.Pending.TS)
		}
		if now.Sub(ts) < pendingTTL {
			continue
		}
		taken, err := a.Dir.TakePending(e.SessionID, e.Hash)
		if err != nil || taken == nil {
			if err != nil {
				a.logError(err)
			}
			continue
		}
		if err := a.SettleOutcome(now, taken, store.OutcomeUnknown, store.SourceExpired, ""); err != nil {
			a.logError(err)
		}
	}
}

func (a *App) logError(err error) {
	if a.LogError != nil && err != nil {
		a.LogError(err)
	}
}
