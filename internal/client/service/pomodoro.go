package service

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

// PomodoroTick streams Pomodoro countdown snapshots to all open windows.
var PomodoroTick = mygo.NewEvent[pomodoro.Snapshot]("pomodoro:tick")

// PomodoroService exposes Pomodoro timer controls and focus statistics to the WebView.
type PomodoroService struct {
	engine *pomodoro.Engine
	store  *store.Store
}

// NewPomodoroService creates a PomodoroService bound to the shared engine and local store.
func NewPomodoroService(eng *pomodoro.Engine, st *store.Store) *PomodoroService {
	return &PomodoroService{engine: eng, store: st}
}

// State returns the current Pomodoro snapshot.
func (p *PomodoroService) State() pomodoro.Snapshot {
	return p.engine.Snapshot()
}

// StartFocus starts a focus countdown, resolving taskTitle automatically when taskID is given.
// If taskID refers to a deleted, missing, or non-todo task, it falls back to free focus without attaching a stale ID.
func (p *PomodoroService) StartFocus(ctx context.Context, taskID string, durationMin int) pomodoro.Snapshot {
	var resolvedID, title string
	if taskID != "" {
		if detail, err := p.store.GetTaskDetail(ctx, taskID); err == nil && detail.Status == domain.StatusTodo {
			resolvedID = detail.ID
			title = detail.Title
		}
	}
	return p.engine.StartFocus(resolvedID, title, durationMin)
}

// StartBreak starts a short or long break countdown.
func (p *PomodoroService) StartBreak(longBreak bool) pomodoro.Snapshot {
	return p.engine.StartBreak(longBreak)
}

// Pause pauses the active countdown.
func (p *PomodoroService) Pause() pomodoro.Snapshot {
	return p.engine.Pause()
}

// Resume resumes a paused countdown.
func (p *PomodoroService) Resume() pomodoro.Snapshot {
	return p.engine.Resume()
}

// Stop ends the current session, saving an aborted FocusSession if at least 60s elapsed.
func (p *PomodoroService) Stop() pomodoro.Snapshot {
	return p.engine.Stop()
}

// Stats returns today, rolling 7-day, and all-time focus statistics plus recent sessions.
func (p *PomodoroService) Stats(ctx context.Context, nowMs int64, timezone string) (store.FocusStats, error) {
	return p.store.FocusStats(ctx, nowMs, timezone)
}
