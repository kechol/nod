package hookio

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/kechol/nod/internal/shell"
	"github.com/kechol/nod/internal/store"
)

// App is nod's Handler over one data directory.
type App struct {
	Dir *store.Dir
	Now func() time.Time
}

const modeRecord = "record"

// PermissionRequest records a request event and falls through.
func (a *App) PermissionRequest(ctx context.Context, in *PermissionRequest) (*Decision, error) {
	now := a.Now()
	proj := FindProject(in.Cwd)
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
		Units:                 firstWordUnits(in),
		Decision:              store.DecisionFallthrough,
		Reason:                modeRecord,
		Mode:                  modeRecord,
		PermissionSuggestions: in.PermissionSuggestions,
	}
	if in.AgentID != "" {
		id := in.AgentID
		req.AgentID = &id
	}
	if err := a.Dir.AppendEvent(now, req); err != nil {
		return nil, fmt.Errorf("record request: %w", err)
	}
	return nil, nil
}

// firstWordUnits keys a Bash call by the base name of its first word.
func firstWordUnits(in *PermissionRequest) []shell.Unit {
	if in.ToolName != "Bash" {
		return nil
	}
	var ti struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(in.ToolInput, &ti); err != nil {
		return nil
	}
	argv := strings.Fields(ti.Command)
	if len(argv) == 0 {
		return nil
	}
	return []shell.Unit{{Key: filepath.Base(argv[0]), Argv: argv}}
}

// PostToolUse is accepted and ignored.
func (a *App) PostToolUse(ctx context.Context, in *PostToolUse) error { return nil }

// Stop is accepted and ignored: transcript matching (spec §7.2) is not
// implemented.
func (a *App) Stop(ctx context.Context, in *Stop) error { return nil }

// SessionEnd is accepted and ignored: pending cleanup at SessionEnd is not
// implemented.
func (a *App) SessionEnd(ctx context.Context, in *SessionEnd) error { return nil }
