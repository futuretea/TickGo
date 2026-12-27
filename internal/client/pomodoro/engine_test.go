package pomodoro

import (
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

func TestPomodoroStateMachineLifecycle(t *testing.T) {
	now := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	var recorded []domain.FocusSession
	var completed []Phase

	eng := NewEngine(Config{
		FocusSec:       120,
		ShortBreakSec:  30,
		LongBreakSec:   60,
		LongBreakEvery: 2,
	}, func() time.Time { return now }, Callbacks{
		OnRecord:   func(s domain.FocusSession) { recorded = append(recorded, s) },
		OnComplete: func(p Phase, _ string) { completed = append(completed, p) },
	})

	snap := eng.StartFocus("task-1", "Deep work", 2)
	if snap.State != StateRunning || snap.RemainingSec != 120 || snap.TrayText != "02:00" {
		t.Fatalf("unexpected start snapshot: %+v", snap)
	}

	// Advance 30s and pause
	now = now.Add(30 * time.Second)
	snap = eng.Pause()
	if snap.State != StatePaused || snap.RemainingSec != 90 || snap.TrayText != "|| 01:30" {
		t.Fatalf("unexpected pause snapshot: %+v", snap)
	}

	// Sleeping while paused does not consume remaining time
	now = now.Add(5 * time.Minute)
	snap = eng.Resume()
	if snap.State != StateRunning || snap.RemainingSec != 90 {
		t.Fatalf("unexpected resume snapshot: %+v", snap)
	}

	// Advance past deadline (simulating OS sleep) -> completes cleanly and transitions to short break
	now = now.Add(95 * time.Second)
	snap = eng.Tick()
	if snap.State != StateIdle || snap.Phase != PhaseShortBreak || snap.CompletedCycles != 1 {
		t.Fatalf("unexpected completion snapshot: %+v", snap)
	}
	if len(recorded) != 1 || recorded[0].Status != domain.FocusStatusCompleted || recorded[0].ActualSec != 120 {
		t.Fatalf("unexpected recorded sessions: %+v", recorded)
	}
	if len(completed) != 1 || completed[0] != PhaseFocus {
		t.Fatalf("unexpected completed phases: %+v", completed)
	}

	// Second focus cycle aborted after 75s records aborted session
	eng.StartFocus("task-2", "Review PR", 2)
	now = now.Add(75 * time.Second)
	snap = eng.Stop()
	if snap.State != StateIdle || snap.TrayText != "" {
		t.Fatalf("unexpected stop snapshot: %+v", snap)
	}
	if len(recorded) != 2 || recorded[1].Status != domain.FocusStatusAborted || recorded[1].ActualSec != 75 {
		t.Fatalf("expected aborted focus session with 75s, got %+v", recorded)
	}
}
