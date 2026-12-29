package pomodoro

import (
	"slices"
	"sync"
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

func TestPauseAtOrPastDeadlineCompletesCleanly(t *testing.T) {
	type completionEvent struct {
		phase Phase
		title string
	}

	newHarness := func(start time.Time) (*Engine, *time.Time, *[]string, *[]domain.FocusSession, *[]completionEvent, *[]Snapshot) {
		now := start
		var events []string
		var recorded []domain.FocusSession
		var completed []completionEvent
		var changes []Snapshot
		var eng *Engine
		eng = NewEngine(Config{
			FocusSec:       120,
			ShortBreakSec:  30,
			LongBreakSec:   60,
			LongBreakEvery: 2,
		}, func() time.Time { return now }, Callbacks{
			OnRecord: func(s domain.FocusSession) {
				events = append(events, "record")
				recorded = append(recorded, s)
				// Re-entrant Snapshot proves e.mu is unlocked during callbacks.
				_ = eng.Snapshot()
			},
			OnComplete: func(p Phase, title string) {
				events = append(events, "complete:"+string(p))
				completed = append(completed, completionEvent{phase: p, title: title})
				_ = eng.Snapshot()
			},
			OnChange: func(s Snapshot) {
				events = append(events, "change")
				changes = append(changes, s)
				_ = eng.Snapshot()
			},
		})
		return eng, &now, &events, &recorded, &completed, &changes
	}

	t.Run("focus_exact_deadline_and_idempotency", func(t *testing.T) {
		eng, now, events, recorded, completed, changes := newHarness(time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC))
		eng.StartFocus("task-a", "Focus exact", 2)
		*events, *changes = nil, nil

		*now = now.Add(120 * time.Second)
		snap := eng.Pause()
		if snap.State != StateIdle || snap.Phase != PhaseShortBreak || snap.CompletedCycles != 1 || snap.TrayText != "" {
			t.Fatalf("Pause at exact focus deadline = %+v, want idle short_break cycles=1", snap)
		}
		if want := []string{"record", "complete:focus", "change"}; !slices.Equal(*events, want) {
			t.Fatalf("callback order = %v, want %v", *events, want)
		}
		if len(*recorded) != 1 {
			t.Fatalf("recorded count = %d, want 1", len(*recorded))
		}
		rec := (*recorded)[0]
		if rec.TaskID == nil || *rec.TaskID != "task-a" || rec.Mode != domain.FocusModePomodoro ||
			rec.PlannedSec != 120 || rec.ActualSec != 120 || rec.Status != domain.FocusStatusCompleted {
			t.Fatalf("unexpected focus record: %+v", rec)
		}
		if len(*completed) != 1 || (*completed)[0] != (completionEvent{phase: PhaseFocus, title: "Focus exact"}) {
			t.Fatalf("unexpected completion events: %+v", *completed)
		}
		if len(*changes) != 1 || (*changes)[0] != snap {
			t.Fatalf("OnChange payload = %+v, want [%+v]", *changes, snap)
		}

		// Repeated Pause and subsequent Tick must not double-record or double-complete.
		*now = now.Add(time.Second)
		again := eng.Pause()
		eng.Tick()
		if again != snap || len(*recorded) != 1 || len(*completed) != 1 {
			t.Fatalf("repeated Pause/Tick mutated completion: snap=%+v recorded=%d completed=%d", again, len(*recorded), len(*completed))
		}
	})

	t.Run("short_and_long_break_past_deadline", func(t *testing.T) {
		eng, now, events, recorded, completed, changes := newHarness(time.Date(2026, 6, 15, 10, 10, 0, 0, time.UTC))

		eng.StartBreak(false)
		*events, *changes = nil, nil
		*now = now.Add(45 * time.Second)
		snap := eng.Pause()
		if snap.State != StateIdle || snap.Phase != PhaseFocus || snap.RemainingSec != 120 || snap.TrayText != "" {
			t.Fatalf("Pause past short_break deadline = %+v, want idle focus 120s", snap)
		}
		if want := []string{"complete:short_break", "change"}; !slices.Equal(*events, want) {
			t.Fatalf("short_break callback order = %v, want %v", *events, want)
		}
		if len(*recorded) != 0 || len(*changes) != 1 || (*changes)[0] != snap {
			t.Fatalf("short_break side effects = recorded:%d changes:%+v", len(*recorded), *changes)
		}

		eng.StartBreak(true)
		*events, *completed = nil, nil
		*now = now.Add(90 * time.Second)
		snap = eng.Pause()
		if snap.State != StateIdle || snap.Phase != PhaseFocus || snap.RemainingSec != 120 {
			t.Fatalf("Pause past long_break deadline = %+v, want idle focus 120s", snap)
		}
		if want := []string{"complete:long_break", "change"}; !slices.Equal(*events, want) {
			t.Fatalf("long_break callback order = %v, want %v", *events, want)
		}
		if len(*completed) != 1 || (*completed)[0].phase != PhaseLongBreak {
			t.Fatalf("expected long_break completion, got %+v", *completed)
		}
	})

	t.Run("second_focus_cycle_triggers_long_break", func(t *testing.T) {
		eng, now, _, recorded, _, _ := newHarness(time.Date(2026, 6, 15, 10, 20, 0, 0, time.UTC))
		eng.StartFocus("task-1", "Cycle 1", 2)
		*now = now.Add(120 * time.Second)
		eng.Pause()

		eng.StartFocus("task-2", "Cycle 2", 2)
		*now = now.Add(5 * time.Minute)
		snap := eng.Pause()
		if snap.State != StateIdle || snap.Phase != PhaseLongBreak || snap.PlannedSec != 60 || snap.CompletedCycles != 2 {
			t.Fatalf("Pause past 2nd focus deadline = %+v, want idle long_break 60s cycles=2", snap)
		}
		if len(*recorded) != 2 || (*recorded)[1].Status != domain.FocusStatusCompleted || (*recorded)[1].ActualSec != 120 {
			t.Fatalf("recorded[1] = %+v, want completed 120s", (*recorded)[1])
		}
	})
}

func TestDualClockOSSleepAndNTPBackwardJump(t *testing.T) {
	baseWall := time.Date(2026, 6, 15, 11, 0, 0, 0, time.UTC)

	t.Run("os_sleep_wall_advances_while_monotonic_frozen_tick", func(t *testing.T) {
		sample := clockSample{wall: baseWall, mono: 0}
		var recorded []domain.FocusSession
		var completed []Phase
		eng := newEngineWithClock(Config{FocusSec: 1500, ShortBreakSec: 300, LongBreakSec: 900, LongBreakEvery: 4},
			func() clockSample { return sample },
			Callbacks{
				OnRecord:   func(s domain.FocusSession) { recorded = append(recorded, s) },
				OnComplete: func(p Phase, _ string) { completed = append(completed, p) },
			})

		eng.StartFocus("task-sleep", "Sleep tick", 25)
		// OS sleeps 25m: wall clock jumps +25m while monotonic clock pauses at +1s.
		sample = clockSample{wall: baseWall.Add(25 * time.Minute), mono: time.Second}
		snap := eng.Tick()
		if snap.State != StateIdle || snap.Phase != PhaseShortBreak || snap.CompletedCycles != 1 {
			t.Fatalf("Tick after OS sleep (wall +25m, mono +1s) = %+v, want completed -> short_break", snap)
		}
		if len(recorded) != 1 || recorded[0].Status != domain.FocusStatusCompleted || recorded[0].ActualSec != 1500 {
			t.Fatalf("recorded = %+v, want 1 completed 1500s session", recorded)
		}
		if len(completed) != 1 || completed[0] != PhaseFocus {
			t.Fatalf("completed = %v, want [focus]", completed)
		}
	})

	t.Run("os_sleep_wall_advances_while_monotonic_frozen_pause", func(t *testing.T) {
		sample := clockSample{wall: baseWall, mono: 0}
		var recorded []domain.FocusSession
		eng := newEngineWithClock(Config{FocusSec: 120, ShortBreakSec: 30, LongBreakSec: 60, LongBreakEvery: 2},
			func() clockSample { return sample },
			Callbacks{OnRecord: func(s domain.FocusSession) { recorded = append(recorded, s) }})

		eng.StartFocus("task-sleep-pause", "Sleep pause", 2)
		// OS sleeps 3m with monotonic clock completely frozen at 0; user hits Pause before ticker fires.
		sample = clockSample{wall: baseWall.Add(3 * time.Minute), mono: 0}
		snap := eng.Pause()
		if snap.State != StateIdle || snap.Phase != PhaseShortBreak || snap.CompletedCycles != 1 {
			t.Fatalf("Pause after OS sleep (wall +3m, mono 0) = %+v, want completed -> short_break", snap)
		}
		if len(recorded) != 1 || recorded[0].Status != domain.FocusStatusCompleted || recorded[0].ActualSec != 120 {
			t.Fatalf("recorded = %+v, want 1 completed 120s session", recorded)
		}
	})

	t.Run("ntp_backward_wall_jump_mono_keeps_advancing_and_clamps_endedAt", func(t *testing.T) {
		sample := clockSample{wall: baseWall, mono: 0}
		var recorded []domain.FocusSession
		eng := newEngineWithClock(Config{FocusSec: 120, ShortBreakSec: 30, LongBreakSec: 60, LongBreakEvery: 2},
			func() clockSample { return sample },
			Callbacks{OnRecord: func(s domain.FocusSession) { recorded = append(recorded, s) }})

		eng.StartFocus("task-ntp-mono", "NTP mono guard", 2)
		// Normal 30s progression.
		sample = clockSample{wall: baseWall.Add(30 * time.Second), mono: 30 * time.Second}
		if snap := eng.Tick(); snap.RemainingSec != 90 {
			t.Fatalf("after 30s Tick RemainingSec = %d, want 90", snap.RemainingSec)
		}

		// NTP steps wall clock back 12m (behind startedAtMs!) while monotonic keeps advancing to 60s.
		sample = clockSample{wall: baseWall.Add(-12*time.Minute + 60*time.Second), mono: 60 * time.Second}
		if snap := eng.Snapshot(); snap.RemainingSec != 60 {
			t.Fatalf("after -12m wall / +60s mono Snapshot RemainingSec = %d, want 60", snap.RemainingSec)
		}
		if snap := eng.Tick(); snap.RemainingSec != 60 {
			t.Fatalf("after -12m wall / +60s mono Tick RemainingSec = %d, want 60", snap.RemainingSec)
		}

		// Monotonic advances to 120s deadline while wall clock is still behind startedAtMs.
		sample = clockSample{wall: baseWall.Add(-12*time.Minute + 120*time.Second), mono: 120 * time.Second}
		snap := eng.Tick()
		if snap.State != StateIdle || snap.Phase != PhaseShortBreak || snap.CompletedCycles != 1 {
			t.Fatalf("completion via monotonic clock under backward wall = %+v, want idle short_break cycles=1", snap)
		}
		if len(recorded) != 1 || recorded[0].Status != domain.FocusStatusCompleted || recorded[0].ActualSec != 120 {
			t.Fatalf("recorded = %+v, want 1 completed 120s session", recorded)
		}
		if recorded[0].EndedAtMs != recorded[0].StartedAtMs {
			t.Fatalf("completeLocked EndedAtMs = %d, want clamped to StartedAtMs (%d)", recorded[0].EndedAtMs, recorded[0].StartedAtMs)
		}
	})

	t.Run("single_clock_backward_jump_and_stop_safety", func(t *testing.T) {
		now := baseWall
		var recorded []domain.FocusSession
		eng := NewEngine(Config{
			FocusSec:       1500,
			ShortBreakSec:  300,
			LongBreakSec:   900,
			LongBreakEvery: 4,
		}, func() time.Time { return now }, Callbacks{
			OnRecord: func(s domain.FocusSession) { recorded = append(recorded, s) },
		})

		eng.StartFocus("task-ntp", "NTP jump test", 25)
		now = now.Add(10 * time.Minute)
		if snap := eng.Tick(); snap.RemainingSec != 900 {
			t.Fatalf("after 10m Tick RemainingSec = %d, want 900", snap.RemainingSec)
		}

		now = now.Add(-12 * time.Minute)
		if snap := eng.Snapshot(); snap.RemainingSec != 900 {
			t.Fatalf("after -12m jump Snapshot RemainingSec = %d, want 900", snap.RemainingSec)
		}
		if snap := eng.Tick(); snap.RemainingSec != 900 {
			t.Fatalf("after -12m jump Tick RemainingSec = %d, want 900", snap.RemainingSec)
		}

		eng.Stop()
		if len(recorded) != 1 || recorded[0].Status != domain.FocusStatusAborted || recorded[0].ActualSec != 600 {
			t.Fatalf("Stop after backward jump recorded = %+v, want aborted ActualSec=600", recorded)
		}
		if recorded[0].EndedAtMs < recorded[0].StartedAtMs {
			t.Fatalf("EndedAtMs (%d) < StartedAtMs (%d)", recorded[0].EndedAtMs, recorded[0].StartedAtMs)
		}
	})

	t.Run("effectiveElapsed_and_remainingSeconds_boundaries", func(t *testing.T) {
		start := clockSample{wall: baseWall, mono: 10 * time.Second}
		// wall > mono (OS sleep)
		if got := effectiveElapsed(start, clockSample{wall: baseWall.Add(25 * time.Minute), mono: 10 * time.Second}); got != 25*time.Minute {
			t.Fatalf("effectiveElapsed(wall > mono) = %v, want 25m", got)
		}
		// mono > wall (NTP backward wall jump)
		if got := effectiveElapsed(start, clockSample{wall: baseWall.Add(-5 * time.Minute), mono: 70 * time.Second}); got != 60*time.Second {
			t.Fatalf("effectiveElapsed(mono > wall) = %v, want 60s", got)
		}
		// both negative clamp to 0
		if got := effectiveElapsed(start, clockSample{wall: baseWall.Add(-time.Minute), mono: 0}); got != 0 {
			t.Fatalf("effectiveElapsed(both negative) = %v, want 0", got)
		}
		// Ceil rounding and non-positive base
		if rem := remainingSeconds(start, 120, clockSample{wall: baseWall.Add(29500 * time.Millisecond), mono: 10*time.Second + 29500*time.Millisecond}); rem != 91 {
			t.Fatalf("remainingSeconds(29.5s elapsed) = %d, want 91", rem)
		}
		if rem := remainingSeconds(start, 0, start); rem != 0 {
			t.Fatalf("remainingSeconds(base=0) = %d, want 0", rem)
		}
	})
}

func TestEngineConcurrentAccessRaceFree(t *testing.T) {
	var mu sync.Mutex
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	var eng *Engine
	eng = NewEngine(Config{FocusSec: 120, ShortBreakSec: 30, LongBreakSec: 60, LongBreakEvery: 2}, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}, Callbacks{
		OnChange: func(s Snapshot) {
			if s.State == StatePaused && s.RemainingSec <= 0 {
				t.Errorf("invalid paused snapshot with remainingSec=%d: %+v", s.RemainingSec, s)
			}
			_ = eng.Snapshot()
		},
		OnRecord: func(rec domain.FocusSession) {
			if rec.EndedAtMs < rec.StartedAtMs {
				t.Errorf("invalid FocusSession timestamps: EndedAtMs=%d < StartedAtMs=%d", rec.EndedAtMs, rec.StartedAtMs)
			}
			_ = eng.Snapshot()
		},
		OnComplete: func(_ Phase, _ string) {
			_ = eng.Snapshot()
		},
	})

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 25 {
				mu.Lock()
				now = now.Add(10 * time.Second)
				mu.Unlock()
				if i%3 == 0 {
					eng.StartBreak(i%2 == 0)
				} else {
					eng.StartFocus("t", "Concurrent", 2)
				}
				eng.Snapshot()
				eng.Tick()
				eng.Pause()
				eng.Resume()
				eng.Stop()
			}
		}()
	}
	wg.Wait()
	eng.Close()
}
