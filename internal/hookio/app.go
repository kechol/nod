package hookio

import (
	"context"
	"time"

	"github.com/kechol/nod/internal/store"
)

// App is nod's Handler over one data directory.
type App struct {
	Dir *store.Dir
	Now func() time.Time
}

// PermissionRequest always falls through.
func (a *App) PermissionRequest(ctx context.Context, in *PermissionRequest) (*Decision, error) {
	return nil, nil
}

// PostToolUse is accepted and ignored.
func (a *App) PostToolUse(ctx context.Context, in *PostToolUse) error { return nil }

// Stop is accepted and ignored: transcript matching (spec §7.2) is not
// implemented.
func (a *App) Stop(ctx context.Context, in *Stop) error { return nil }

// SessionEnd is accepted and ignored: pending cleanup at SessionEnd is not
// implemented.
func (a *App) SessionEnd(ctx context.Context, in *SessionEnd) error { return nil }
