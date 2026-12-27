package reminder

import (
	"context"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
)

func TestSchedulerFiresReminderOnce(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer st.Close()

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	remindAt := now.Add(-5 * time.Second).UnixMilli()
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:      "Standup meeting",
		RemindAtMs: &remindAt,
	}); err != nil {
		t.Fatalf("CreateTaskWithInput: %v", err)
	}

	var fired []string
	sched := NewScheduler(st, func(_, _, body string) {
		fired = append(fired, body)
	}, time.Second, func() time.Time { return now })

	sched.CheckOnce(ctx)
	sched.CheckOnce(ctx)

	if len(fired) != 1 || fired[0] != "Standup meeting" {
		t.Fatalf("expected reminder to fire once, got %v", fired)
	}
}
