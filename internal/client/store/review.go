package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

const (
	defaultReviewDays = 7
	maxReviewDays     = 90
	maxStalledSignals = 10
)

// ReviewOptions configures rolling completion, focus, and procrastination review aggregation.
type ReviewOptions struct {
	NowMs    int64  `json:"nowMs,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Days     int    `json:"days,omitempty"`
}

// ReviewCompletedTask summarizes a task completed within the review period.
type ReviewCompletedTask struct {
	ID                     string          `json:"id"`
	Title                  string          `json:"title"`
	ListName               string          `json:"listName,omitempty"`
	Priority               domain.Priority `json:"priority"`
	CompletedDate          string          `json:"completedDate"`
	DueDate                string          `json:"dueDate,omitempty"`
	WasOverdueAtCompletion bool            `json:"wasOverdueAtCompletion"`
}

// ReviewFocusByTask aggregates focused minutes per task.
type ReviewFocusByTask struct {
	TaskID       *string `json:"taskId,omitempty"`
	TaskTitle    string  `json:"taskTitle"`
	SessionCount int     `json:"sessionCount"`
	Minutes      int     `json:"minutes"`
}

// ReviewFocusByDay aggregates focused minutes per local calendar date.
type ReviewFocusByDay struct {
	Date         string `json:"date"`
	SessionCount int    `json:"sessionCount"`
	Minutes      int    `json:"minutes"`
}

// ReviewFocusSummary aggregates Pomodoro focus sessions within the review window.
type ReviewFocusSummary struct {
	TotalSessions     int                 `json:"totalSessions"`
	CompletedSessions int                 `json:"completedSessions"`
	AbortedSessions   int                 `json:"abortedSessions"`
	TotalMinutes      int                 `json:"totalMinutes"`
	ByTask            []ReviewFocusByTask `json:"byTask"`
	ByDay             []ReviewFocusByDay  `json:"byDay"`
}

// StalledTaskSignal identifies a long-overdue or long-unscheduled active todo task.
type StalledTaskSignal struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	ListName    string          `json:"listName,omitempty"`
	Priority    domain.Priority `json:"priority"`
	DueDate     string          `json:"dueDate,omitempty"`
	DaysOverdue int             `json:"daysOverdue,omitempty"`
	AgeDays     int             `json:"ageDays"`
}

// ReviewStalledSignals surfaces procrastination signals (excluding wont_do tasks).
type ReviewStalledSignals struct {
	MostOverdue       []StalledTaskSignal `json:"mostOverdue"`
	OldestUnscheduled []StalledTaskSignal `json:"oldestUnscheduled"`
}

// ReviewSummary aggregates completed tasks, focus stats, and stalled signals for N days.
type ReviewSummary struct {
	PeriodStartDate string                `json:"periodStartDate"`
	PeriodEndDate   string                `json:"periodEndDate"`
	Timezone        string                `json:"timezone"`
	Days            int                   `json:"days"`
	CompletedCount  int                   `json:"completedCount"`
	CompletedTasks  []ReviewCompletedTask `json:"completedTasks"`
	FocusSummary    ReviewFocusSummary    `json:"focusSummary"`
	StalledSignals  ReviewStalledSignals  `json:"stalledSignals"`
}

// BuildReviewSummary aggregates completed tasks, focus sessions, and stalled todo signals.
func (s *Store) BuildReviewSummary(ctx context.Context, opts ReviewOptions) (ReviewSummary, error) {
	nowMs, tzName, loc := resolveClock(opts.NowMs, opts.Timezone)
	days := clampInt(opts.Days, defaultReviewDays, 1, maxReviewDays)

	now := time.UnixMilli(nowMs).In(loc)
	startTime := time.Date(now.Year(), now.Month(), now.Day()-(days-1), 0, 0, 0, 0, loc)
	startMs := startTime.UnixMilli()
	todayDate := now.Format("2006-01-02")

	lists, err := s.ListLists(ctx)
	if err != nil {
		return ReviewSummary{}, err
	}
	listNames := make(map[string]string, len(lists))
	for _, l := range lists {
		listNames[l.ID] = l.Name
	}

	completed, err := s.loadCompletedInWindow(ctx, startMs, loc, listNames)
	if err != nil {
		return ReviewSummary{}, err
	}
	focus, err := s.loadReviewFocusSummary(ctx, startMs, loc)
	if err != nil {
		return ReviewSummary{}, err
	}
	stalled, err := s.loadStalledSignals(ctx, nowMs, todayDate, loc, listNames)
	if err != nil {
		return ReviewSummary{}, err
	}

	return ReviewSummary{
		PeriodStartDate: startTime.Format("2006-01-02"),
		PeriodEndDate:   todayDate,
		Timezone:        tzName,
		Days:            days,
		CompletedCount:  len(completed),
		CompletedTasks:  completed,
		FocusSummary:    focus,
		StalledSignals:  stalled,
	}, nil
}

func (s *Store) loadCompletedInWindow(
	ctx context.Context,
	startMs int64,
	loc *time.Location,
	listNames map[string]string,
) ([]ReviewCompletedTask, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, list_id, title, priority, due_at_ms, due_all_day, COALESCE(completed_at_ms, updated_at_ms)
		FROM tasks
		WHERE deleted_at_ms IS NULL AND status = 'done' AND COALESCE(completed_at_ms, updated_at_ms) >= ?
		ORDER BY COALESCE(completed_at_ms, updated_at_ms) DESC, id DESC
		LIMIT 200
	`, startMs)
	if err != nil {
		return nil, fmt.Errorf("query completed tasks for review: %w", err)
	}
	out := make([]ReviewCompletedTask, 0, len(rows.Values))
	for _, r := range rows.Values {
		listID := asStringPtr(r[1])
		dueAtMs := asInt64Ptr(r[4])
		dueAllDay := asInt64(r[5]) != 0
		compMs := asInt64(r[6])
		item := ReviewCompletedTask{
			ID:            asString(r[0]),
			Title:         asString(r[2]),
			Priority:      domain.Priority(asInt64(r[3])),
			CompletedDate: formatLocalDate(compMs, loc),
		}
		if listID != nil {
			item.ListName = listNames[*listID]
		}
		if dueAtMs != nil {
			item.DueDate = formatDueDateOrTime(*dueAtMs, dueAllDay, loc)
			item.WasOverdueAtCompletion = compMs > *dueAtMs
		}
		out = append(out, item)
	}
	return out, nil
}

type focusTaskAcc struct {
	taskID *string
	title  string
	count  int
	sec    int64
}

type focusDayAcc struct {
	count int
	sec   int64
}

func (s *Store) loadReviewFocusSummary(ctx context.Context, startMs int64, loc *time.Location) (ReviewFocusSummary, error) {
	rows, err := s.db.Query(ctx, `
		SELECT f.task_id, COALESCE(t.title, ''), f.actual_sec, f.started_at_ms, f.status
		FROM focus_sessions f
		LEFT JOIN tasks t ON t.id = f.task_id
		WHERE f.deleted_at_ms IS NULL AND f.started_at_ms >= ? AND f.actual_sec > 0
		ORDER BY f.started_at_ms DESC
	`, startMs)
	if err != nil {
		return ReviewFocusSummary{}, fmt.Errorf("query review focus sessions: %w", err)
	}

	summary := ReviewFocusSummary{ByTask: []ReviewFocusByTask{}, ByDay: []ReviewFocusByDay{}}
	byTask := map[string]*focusTaskAcc{}
	byDay := map[string]*focusDayAcc{}
	var totalSec int64

	for _, r := range rows.Values {
		totalSec += accumulateFocusRow(&summary, byTask, byDay, r, loc)
	}
	summary.TotalMinutes = int(totalSec / 60)
	summary.ByTask, summary.ByDay = buildSortedFocusBreakdowns(byTask, byDay)
	return summary, nil
}

func accumulateFocusRow(
	summary *ReviewFocusSummary,
	byTask map[string]*focusTaskAcc,
	byDay map[string]*focusDayAcc,
	r []any,
	loc *time.Location,
) int64 {
	taskID := asStringPtr(r[0])
	title := asString(r[1])
	sec := asInt64(r[2])
	startedMs := asInt64(r[3])
	status := domain.FocusStatus(asString(r[4]))

	summary.TotalSessions++
	if status == domain.FocusStatusCompleted {
		summary.CompletedSessions++
	} else {
		summary.AbortedSessions++
	}

	taskKey := "__free__"
	if taskID != nil {
		taskKey = *taskID
	}
	if title == "" {
		title = "自由专注"
	}
	ta, ok := byTask[taskKey]
	if !ok {
		ta = &focusTaskAcc{taskID: taskID, title: title}
		byTask[taskKey] = ta
	}
	ta.count++
	ta.sec += sec

	day := formatLocalDate(startedMs, loc)
	da, ok := byDay[day]
	if !ok {
		da = &focusDayAcc{}
		byDay[day] = da
	}
	da.count++
	da.sec += sec
	return sec
}

func buildSortedFocusBreakdowns(
	byTask map[string]*focusTaskAcc,
	byDay map[string]*focusDayAcc,
) ([]ReviewFocusByTask, []ReviewFocusByDay) {
	tasksOut := make([]ReviewFocusByTask, 0, len(byTask))
	for _, ta := range byTask {
		tasksOut = append(tasksOut, ReviewFocusByTask{
			TaskID:       ta.taskID,
			TaskTitle:    ta.title,
			SessionCount: ta.count,
			Minutes:      int(ta.sec / 60),
		})
	}
	slices.SortFunc(tasksOut, func(a, b ReviewFocusByTask) int {
		if b.Minutes != a.Minutes {
			return b.Minutes - a.Minutes
		}
		return strings.Compare(a.TaskTitle, b.TaskTitle)
	})

	daysOut := make([]ReviewFocusByDay, 0, len(byDay))
	for day, da := range byDay {
		daysOut = append(daysOut, ReviewFocusByDay{
			Date:         day,
			SessionCount: da.count,
			Minutes:      int(da.sec / 60),
		})
	}
	slices.SortFunc(daysOut, func(a, b ReviewFocusByDay) int {
		return strings.Compare(a.Date, b.Date)
	})
	return tasksOut, daysOut
}

func (s *Store) loadStalledSignals(
	ctx context.Context,
	nowMs int64,
	todayDate string,
	loc *time.Location,
	listNames map[string]string,
) (ReviewStalledSignals, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, list_id, title, priority, due_at_ms, due_all_day, created_at_ms
		FROM tasks
		WHERE deleted_at_ms IS NULL AND status = 'todo'
	`)
	if err != nil {
		return ReviewStalledSignals{}, fmt.Errorf("query stalled todo tasks: %w", err)
	}
	todayMidnight := localMidnight(nowMs, loc)
	overdue := make([]StalledTaskSignal, 0)
	unscheduled := make([]StalledTaskSignal, 0)

	for _, r := range rows.Values {
		sig, isOverdue, isUnscheduled := buildStalledSignal(r, nowMs, todayDate, todayMidnight, loc, listNames)
		if isUnscheduled {
			unscheduled = append(unscheduled, sig)
		} else if isOverdue {
			overdue = append(overdue, sig)
		}
	}
	return ReviewStalledSignals{
		MostOverdue:       topStalledSignals(overdue, true),
		OldestUnscheduled: topStalledSignals(unscheduled, false),
	}, nil
}

func buildStalledSignal(
	r []any,
	nowMs int64,
	todayDate string,
	todayMidnight time.Time,
	loc *time.Location,
	listNames map[string]string,
) (sig StalledTaskSignal, isOverdue bool, isUnscheduled bool) {
	listID := asStringPtr(r[1])
	dueAtMs := asInt64Ptr(r[4])
	dueAllDay := asInt64(r[5]) != 0
	createdMs := asInt64(r[6])

	sig = StalledTaskSignal{
		ID:       asString(r[0]),
		Title:    asString(r[2]),
		Priority: domain.Priority(asInt64(r[3])),
		AgeDays:  max(0, int((nowMs-createdMs)/(24*3600*1000))),
	}
	if listID != nil {
		sig.ListName = listNames[*listID]
	}
	if dueAtMs == nil {
		return sig, false, true
	}
	if formatLocalDate(*dueAtMs, loc) < todayDate {
		sig.DueDate = formatDueDateOrTime(*dueAtMs, dueAllDay, loc)
		sig.DaysOverdue = max(1, int(todayMidnight.Sub(localMidnight(*dueAtMs, loc))/(24*time.Hour)))
		return sig, true, false
	}
	return sig, false, false
}

func topStalledSignals(items []StalledTaskSignal, byOverdue bool) []StalledTaskSignal {
	slices.SortFunc(items, func(a, b StalledTaskSignal) int {
		if byOverdue && b.DaysOverdue != a.DaysOverdue {
			return b.DaysOverdue - a.DaysOverdue
		}
		if !byOverdue && b.AgeDays != a.AgeDays {
			return b.AgeDays - a.AgeDays
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(items) > maxStalledSignals {
		return items[:maxStalledSignals]
	}
	return items
}
