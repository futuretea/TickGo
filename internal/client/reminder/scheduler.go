package reminder

import (
	"context"
	"sync"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
)

// Store defines the local persistence methods required by the reminder scheduler.
type Store interface {
	PendingDueReminders(ctx context.Context, nowMs int64) ([]store.DueReminder, error)
	MarkReminderFired(ctx context.Context, taskID string, remindAtMs, firedAtMs int64) error
}

// Notifier delivers a local OS notification.
type Notifier func(id, title, body string)

// Scheduler polls local SQLite for due task reminders and fires each once.
type Scheduler struct {
	store    Store
	notify   Notifier
	interval time.Duration
	nowFn    func() time.Time

	mu      sync.Mutex
	stopCh  chan struct{}
	stopped bool
}

// NewScheduler constructs a reminder scheduler.
func NewScheduler(st Store, notify Notifier, interval time.Duration, nowFn func() time.Time) *Scheduler {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Scheduler{
		store:    st,
		notify:   notify,
		interval: interval,
		nowFn:    nowFn,
		stopCh:   make(chan struct{}),
	}
}

// Run polls on interval until Close or ctx cancellation.
func (s *Scheduler) Run(ctx context.Context) {
	s.CheckOnce(ctx)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.CheckOnce(ctx)
		}
	}
}

// CheckOnce scans for due reminders and dispatches notifications.
func (s *Scheduler) CheckOnce(ctx context.Context) {
	nowMs := s.nowFn().UnixMilli()
	due, err := s.store.PendingDueReminders(ctx, nowMs)
	if err != nil {
		return
	}
	for _, r := range due {
		if s.notify != nil {
			s.notify("reminder-"+r.TaskID, "任务提醒", r.Title)
		}
		_ = s.store.MarkReminderFired(ctx, r.TaskID, r.RemindAtMs, nowMs)
	}
}

// Close stops the scheduler loop.
func (s *Scheduler) Close() {
	s.mu.Lock()
	if !s.stopped {
		s.stopped = true
		close(s.stopCh)
	}
	s.mu.Unlock()
}
