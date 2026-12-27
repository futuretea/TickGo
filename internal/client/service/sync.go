package service

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/syncer"
)

// SyncStatusChanged notifies open windows whenever sync state, pending count, or login status changes.
var SyncStatusChanged = mygo.NewEvent[syncer.Status]("sync:status")

// SyncService exposes self-hosted sync authentication and manual sync controls to the WebView.
type SyncService struct {
	engine *syncer.Engine
}

// NewSyncService creates a SyncService wrapping the client sync engine.
func NewSyncService(eng *syncer.Engine) *SyncService {
	return &SyncService{engine: eng}
}

// Status returns the current account and sync status.
func (s *SyncService) Status(ctx context.Context) syncer.Status {
	return s.engine.Status(ctx)
}

// Register creates an account on serverURL, secures tokens in Keychain, and runs initial sync.
func (s *SyncService) Register(ctx context.Context, serverURL, email, password string) (syncer.Status, error) {
	return s.engine.Register(ctx, serverURL, email, password)
}

// Login authenticates with serverURL, secures tokens in Keychain, and runs initial sync.
func (s *SyncService) Login(ctx context.Context, serverURL, email, password string) (syncer.Status, error) {
	return s.engine.Login(ctx, serverURL, email, password)
}

// Logout signs out from the sync server, clears Keychain tokens, and keeps local tasks intact.
func (s *SyncService) Logout(ctx context.Context) syncer.Status {
	return s.engine.Logout(ctx)
}

// SyncNow triggers an immediate push/pull sync cycle.
func (s *SyncService) SyncNow(ctx context.Context) (syncer.Status, error) {
	err := s.engine.SyncNow(ctx)
	return s.engine.Status(ctx), err
}
