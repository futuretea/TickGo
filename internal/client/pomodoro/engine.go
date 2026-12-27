package pomodoro

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

// Phase identifies the current Pomodoro phase.
type Phase string

const (
	PhaseFocus      Phase = "focus"
	PhaseShortBreak Phase = "short_break"
	PhaseLongBreak  Phase = "long_break"
)

// State identifies whether the timer is idle, running, or paused.
type State string

const (
	StateIdle    State = "idle"
	StateRunning State = "running"
	StatePaused  State = "paused"
)

// Config configures default phase lengths in seconds.
type Config struct {
	FocusSec       int64
	ShortBreakSec  int64
	LongBreakSec   int64
	LongBreakEvery int
}

// DefaultConfig returns standard 25/5/15 Pomodoro intervals.
func DefaultConfig() Config {
	return Config{
		FocusSec:       25 * 60,
		ShortBreakSec:  5 * 60,
		LongBreakSec:   15 * 60,
		LongBreakEvery: 4,
	}
}

// Snapshot is the JSON-serializable state pushed to the UI and desktop tray.
type Snapshot struct {
	Phase           Phase  `json:"phase"`
	State           State  `json:"state"`
	TaskID          string `json:"taskId,omitempty"`
	TaskTitle       string `json:"taskTitle,omitempty"`
	PlannedSec      int64  `json:"plannedSec"`
	RemainingSec    int64  `json:"remainingSec"`
	CompletedCycles int    `json:"completedCycles"`
	TrayText        string `json:"trayText"`
}

// Callbacks receive lifecycle notifications from the Engine without coupling to UI/storage.
type Callbacks struct {
	OnChange   func(Snapshot)
	OnRecord   func(domain.FocusSession)
	OnComplete func(phase Phase, taskTitle string)
}

// Engine implements a drift-free Pomodoro state machine driven by wall/monotonic deadlines.
type Engine struct {
	mu      sync.Mutex
	cfg     Config
	nowFn   func() time.Time
	cb      Callbacks
	stopCh  chan struct{}
	stopped bool

	phase           Phase
	state           State
	taskID          string
	taskTitle       string
	plannedSec      int64
	remainingSec    int64
	startedAtMs     int64
	deadline        time.Time
	completedCycles int
}

// NewEngine creates an idle Pomodoro engine with the supplied config, clock, and callbacks.
func NewEngine(cfg Config, nowFn func() time.Time, cb Callbacks) *Engine {
	if cfg.FocusSec <= 0 {
		cfg = DefaultConfig()
	}
	if cfg.LongBreakEvery <= 0 {
		cfg.LongBreakEvery = 4
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Engine{
		cfg:          cfg,
		nowFn:        nowFn,
		cb:           cb,
		stopCh:       make(chan struct{}),
		phase:        PhaseFocus,
		state:        StateIdle,
		plannedSec:   cfg.FocusSec,
		remainingSec: cfg.FocusSec,
	}
}

// RunTicker drives 1-second timer updates until Close is called.
func (e *Engine) RunTicker() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-ticker.C:
			e.Tick()
		}
	}
}

// Close stops the background ticker goroutine.
func (e *Engine) Close() {
	e.mu.Lock()
	if !e.stopped {
		e.stopped = true
		close(e.stopCh)
	}
	e.mu.Unlock()
}

// Snapshot returns the current timer state.
func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked(e.nowFn())
}

// StartFocus starts a focus countdown, optionally linked to a task.
func (e *Engine) StartFocus(taskID, taskTitle string, durationMin int) Snapshot {
	e.mu.Lock()
	sec := e.cfg.FocusSec
	if durationMin > 0 && durationMin <= 180 {
		sec = int64(durationMin) * 60
	}
	now := e.nowFn()
	e.phase = PhaseFocus
	e.state = StateRunning
	e.taskID = taskID
	e.taskTitle = taskTitle
	e.plannedSec = sec
	e.remainingSec = sec
	e.startedAtMs = now.UnixMilli()
	e.deadline = now.Add(time.Duration(sec) * time.Second)
	snap := e.snapshotLocked(now)
	e.mu.Unlock()

	e.emitChange(snap)
	return snap
}

// StartBreak starts a short or long break countdown.
func (e *Engine) StartBreak(longBreak bool) Snapshot {
	e.mu.Lock()
	now := e.nowFn()
	if longBreak {
		e.phase = PhaseLongBreak
		e.plannedSec = e.cfg.LongBreakSec
	} else {
		e.phase = PhaseShortBreak
		e.plannedSec = e.cfg.ShortBreakSec
	}
	e.state = StateRunning
	e.remainingSec = e.plannedSec
	e.startedAtMs = now.UnixMilli()
	e.deadline = now.Add(time.Duration(e.plannedSec) * time.Second)
	snap := e.snapshotLocked(now)
	e.mu.Unlock()

	e.emitChange(snap)
	return snap
}

// Pause freezes the active countdown while preserving remaining seconds.
func (e *Engine) Pause() Snapshot {
	e.mu.Lock()
	now := e.nowFn()
	if e.state == StateRunning {
		e.remainingSec = remainingSeconds(e.deadline, now)
		e.state = StatePaused
	}
	snap := e.snapshotLocked(now)
	e.mu.Unlock()

	e.emitChange(snap)
	return snap
}

// Resume restarts a paused countdown from its frozen remaining seconds.
func (e *Engine) Resume() Snapshot {
	e.mu.Lock()
	now := e.nowFn()
	if e.state == StatePaused && e.remainingSec > 0 {
		e.state = StateRunning
		e.deadline = now.Add(time.Duration(e.remainingSec) * time.Second)
	}
	snap := e.snapshotLocked(now)
	e.mu.Unlock()

	e.emitChange(snap)
	return snap
}

// Stop cancels the current session. If a focus session ran at least 60s, it records an aborted FocusSession.
func (e *Engine) Stop() Snapshot {
	var record *domain.FocusSession

	e.mu.Lock()
	now := e.nowFn()
	if e.state != StateIdle {
		rem := e.remainingSec
		if e.state == StateRunning {
			rem = remainingSeconds(e.deadline, now)
		}
		elapsed := max(e.plannedSec-rem, 0)
		if e.phase == PhaseFocus && elapsed >= 60 {
			var tid *string
			if e.taskID != "" {
				id := e.taskID
				tid = &id
			}
			record = &domain.FocusSession{
				TaskID:      tid,
				Mode:        domain.FocusModePomodoro,
				PlannedSec:  e.plannedSec,
				ActualSec:   elapsed,
				StartedAtMs: e.startedAtMs,
				EndedAtMs:   now.UnixMilli(),
				Status:      domain.FocusStatusAborted,
			}
		}
	}
	e.phase = PhaseFocus
	e.state = StateIdle
	e.plannedSec = e.cfg.FocusSec
	e.remainingSec = e.cfg.FocusSec
	snap := e.snapshotLocked(now)
	e.mu.Unlock()

	if record != nil && e.cb.OnRecord != nil {
		e.cb.OnRecord(*record)
	}
	e.emitChange(snap)
	return snap
}

// Tick evaluates deadline progress, completes the active phase when elapsed, and notifies callbacks.
func (e *Engine) Tick() Snapshot {
	var (
		changed        bool
		completedPhase Phase
		completedTitle string
		record         *domain.FocusSession
		snap           Snapshot
	)

	e.mu.Lock()
	now := e.nowFn()
	if e.state == StateRunning {
		rem := remainingSeconds(e.deadline, now)
		if rem <= 0 {
			completedPhase = e.phase
			completedTitle = e.taskTitle
			if e.phase == PhaseFocus {
				var tid *string
				if e.taskID != "" {
					id := e.taskID
					tid = &id
				}
				record = &domain.FocusSession{
					TaskID:      tid,
					Mode:        domain.FocusModePomodoro,
					PlannedSec:  e.plannedSec,
					ActualSec:   e.plannedSec,
					StartedAtMs: e.startedAtMs,
					EndedAtMs:   now.UnixMilli(),
					Status:      domain.FocusStatusCompleted,
				}
				e.completedCycles++
				if e.completedCycles%e.cfg.LongBreakEvery == 0 {
					e.phase = PhaseLongBreak
					e.plannedSec = e.cfg.LongBreakSec
				} else {
					e.phase = PhaseShortBreak
					e.plannedSec = e.cfg.ShortBreakSec
				}
			} else {
				e.phase = PhaseFocus
				e.plannedSec = e.cfg.FocusSec
			}
			e.state = StateIdle
			e.remainingSec = e.plannedSec
			changed = true
		} else if rem != e.remainingSec {
			e.remainingSec = rem
			changed = true
		}
	}
	snap = e.snapshotLocked(now)
	e.mu.Unlock()

	if record != nil && e.cb.OnRecord != nil {
		e.cb.OnRecord(*record)
	}
	if completedPhase != "" && e.cb.OnComplete != nil {
		e.cb.OnComplete(completedPhase, completedTitle)
	}
	if changed {
		e.emitChange(snap)
	}
	return snap
}

func (e *Engine) snapshotLocked(now time.Time) Snapshot {
	rem := e.remainingSec
	if e.state == StateRunning {
		rem = remainingSeconds(e.deadline, now)
	}
	return Snapshot{
		Phase:           e.phase,
		State:           e.state,
		TaskID:          e.taskID,
		TaskTitle:       e.taskTitle,
		PlannedSec:      e.plannedSec,
		RemainingSec:    rem,
		CompletedCycles: e.completedCycles,
		TrayText:        formatTrayText(e.state, rem),
	}
}

func (e *Engine) emitChange(snap Snapshot) {
	if e.cb.OnChange != nil {
		e.cb.OnChange(snap)
	}
}

func remainingSeconds(deadline, now time.Time) int64 {
	diff := deadline.Sub(now).Seconds()
	if diff <= 0 {
		return 0
	}
	return int64(math.Ceil(diff))
}

func formatTrayText(state State, remSec int64) string {
	if state == StateIdle {
		return ""
	}
	mins := remSec / 60
	secs := remSec % 60
	clock := fmt.Sprintf("%02d:%02d", mins, secs)
	if state == StatePaused {
		return "|| " + clock
	}
	return clock
}
