package analytics

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

const (
	defaultReviewDays       = 7
	maxReviewDays           = 90
	maxReviewCompletedTasks = 200
	maxStalledSignals       = 10
)

// ReviewOptions configures rolling completion, focus, and procrastination review aggregation.
type ReviewOptions struct {
	NowMs    int64  `json:"nowMs,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Days     int    `json:"days,omitempty"`
	ListID   string `json:"listId,omitempty"`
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
	ListID          string                `json:"listId,omitempty"`
	ListName        string                `json:"listName,omitempty"`
	CompletedCount  int                   `json:"completedCount"`
	CompletedTasks  []ReviewCompletedTask `json:"completedTasks"`
	FocusSummary    ReviewFocusSummary    `json:"focusSummary"`
	StalledSignals  ReviewStalledSignals  `json:"stalledSignals"`
}

// BuildReviewSummary aggregates completed tasks, focus sessions, and stalled todo signals.
func BuildReviewSummary(ctx context.Context, st *store.Store, opts ReviewOptions) (ReviewSummary, error) {
	nowMs, tzName, loc := resolveClock(opts.NowMs, opts.Timezone)
	days := clampInt(opts.Days, defaultReviewDays, 1, maxReviewDays)
	listID := strings.TrimSpace(opts.ListID)

	now := time.UnixMilli(nowMs).In(loc)
	startTime := time.Date(now.Year(), now.Month(), now.Day()-(days-1), 0, 0, 0, 0, loc)
	startMs := startTime.UnixMilli()
	todayDate := now.Format("2006-01-02")

	lists, err := st.ListLists(ctx)
	if err != nil {
		return ReviewSummary{}, err
	}
	listNames := make(map[string]string, len(lists))
	for _, l := range lists {
		listNames[l.ID] = l.Name
	}

	completed, err := loadCompletedInWindow(ctx, st, startMs, listID, loc, listNames)
	if err != nil {
		return ReviewSummary{}, err
	}
	focus, err := loadReviewFocusSummary(ctx, st, startMs, listID, loc)
	if err != nil {
		return ReviewSummary{}, err
	}
	stalled, err := loadStalledSignals(ctx, st, nowMs, todayDate, listID, loc, listNames)
	if err != nil {
		return ReviewSummary{}, err
	}

	return ReviewSummary{
		PeriodStartDate: startTime.Format("2006-01-02"),
		PeriodEndDate:   todayDate,
		Timezone:        tzName,
		Days:            days,
		ListID:          listID,
		ListName:        listNames[listID],
		CompletedCount:  len(completed),
		CompletedTasks:  completed,
		FocusSummary:    focus,
		StalledSignals:  stalled,
	}, nil
}

func loadCompletedInWindow(
	ctx context.Context,
	st *store.Store,
	startMs int64,
	listID string,
	loc *time.Location,
	listNames map[string]string,
) ([]ReviewCompletedTask, error) {
	tasks, err := st.ListCompletedTasksInListSince(ctx, startMs, listID, maxReviewCompletedTasks)
	if err != nil {
		return nil, err
	}
	out := make([]ReviewCompletedTask, 0, len(tasks))
	for _, t := range tasks {
		compMs := t.UpdatedAtMs
		if t.CompletedAtMs != nil {
			compMs = *t.CompletedAtMs
		}
		item := ReviewCompletedTask{
			ID:            t.ID,
			Title:         t.Title,
			Priority:      t.Priority,
			CompletedDate: formatLocalDate(compMs, loc),
		}
		if t.ListID != nil {
			item.ListName = listNames[*t.ListID]
		}
		if t.DueAtMs != nil {
			item.DueDate = formatDueDateOrTime(*t.DueAtMs, t.DueAllDay, loc)
			item.WasOverdueAtCompletion = compMs > *t.DueAtMs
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

func loadReviewFocusSummary(ctx context.Context, st *store.Store, startMs int64, listID string, loc *time.Location) (ReviewFocusSummary, error) {
	rows, err := st.ListFocusSessionsWithTitleSince(ctx, startMs)
	if err != nil {
		return ReviewFocusSummary{}, err
	}

	summary := ReviewFocusSummary{ByTask: []ReviewFocusByTask{}, ByDay: []ReviewFocusByDay{}}
	byTask := map[string]*focusTaskAcc{}
	byDay := map[string]*focusDayAcc{}
	var totalSec int64

	for _, r := range rows {
		if listID != "" && (r.TaskListID == nil || *r.TaskListID != listID) {
			continue
		}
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
	r store.FocusSessionRow,
	loc *time.Location,
) int64 {
	summary.TotalSessions++
	if r.Status == domain.FocusStatusCompleted {
		summary.CompletedSessions++
	} else {
		summary.AbortedSessions++
	}

	taskKey := "__free__"
	if r.TaskID != nil {
		taskKey = *r.TaskID
	}
	title := r.TaskTitle
	if title == "" {
		title = "自由专注"
	}
	ta, ok := byTask[taskKey]
	if !ok {
		ta = &focusTaskAcc{taskID: r.TaskID, title: title}
		byTask[taskKey] = ta
	}
	ta.count++
	ta.sec += r.ActualSec

	day := formatLocalDate(r.StartedAtMs, loc)
	da, ok := byDay[day]
	if !ok {
		da = &focusDayAcc{}
		byDay[day] = da
	}
	da.count++
	da.sec += r.ActualSec
	return r.ActualSec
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

func loadStalledSignals(
	ctx context.Context,
	st *store.Store,
	nowMs int64,
	todayDate string,
	listID string,
	loc *time.Location,
	listNames map[string]string,
) (ReviewStalledSignals, error) {
	tasks, err := st.ListActiveTodoTasks(ctx)
	if err != nil {
		return ReviewStalledSignals{}, err
	}
	todayMidnight := localMidnight(nowMs, loc)
	overdue := make([]StalledTaskSignal, 0)
	unscheduled := make([]StalledTaskSignal, 0)

	for _, t := range tasks {
		if listID != "" && (t.ListID == nil || *t.ListID != listID) {
			continue
		}
		sig, isOverdue, isUnscheduled := buildStalledSignal(t, nowMs, todayDate, todayMidnight, loc, listNames)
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
	t domain.Task,
	nowMs int64,
	todayDate string,
	todayMidnight time.Time,
	loc *time.Location,
	listNames map[string]string,
) (sig StalledTaskSignal, isOverdue bool, isUnscheduled bool) {
	sig = StalledTaskSignal{
		ID:       t.ID,
		Title:    t.Title,
		Priority: t.Priority,
		AgeDays:  max(0, int((nowMs-t.CreatedAtMs)/(24*3600*1000))),
	}
	if t.ListID != nil {
		sig.ListName = listNames[*t.ListID]
	}
	if t.DueAtMs == nil {
		return sig, false, true
	}
	if formatLocalDate(*t.DueAtMs, loc) < todayDate {
		sig.DueDate = formatDueDateOrTime(*t.DueAtMs, t.DueAllDay, loc)
		sig.DaysOverdue = max(1, int(todayMidnight.Sub(localMidnight(*t.DueAtMs, loc))/(24*time.Hour)))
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
