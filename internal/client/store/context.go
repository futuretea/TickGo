package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

const (
	defaultContextHorizonDays = 7
	maxContextHorizonDays     = 31
	defaultMaxPerBucket       = 30
	maxAllowedPerBucket       = 200
	defaultRecentBatchLimit   = 5
	maxNoteSnippetRunes       = 120
)

// ContextOptions configures compact LLM-friendly workspace context aggregation.
type ContextOptions struct {
	NowMs            int64  `json:"nowMs,omitempty"`
	Timezone         string `json:"timezone,omitempty"`
	HorizonDays      int    `json:"horizonDays,omitempty"`
	ListID           string `json:"listId,omitempty"`
	MaxPerBucket     int    `json:"maxPerBucket,omitempty"`
	RecentBatchLimit int    `json:"recentBatchLimit,omitempty"`
}

// ContextListSummary summarizes an active custom list and its open task count.
type ContextListSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	ActiveCount int64  `json:"activeCount"`
}

// ContextTagSummary summarizes an active tag and its open task count.
type ContextTagSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	ActiveCount int64  `json:"activeCount"`
}

// ContextTaskSummary is a bounded, compact projection of a task for LLM/CLI planning.
type ContextTaskSummary struct {
	ID               string          `json:"id"`
	Title            string          `json:"title"`
	ListID           *string         `json:"listId,omitempty"`
	ListName         string          `json:"listName,omitempty"`
	Priority         domain.Priority `json:"priority"`
	Quadrant         int             `json:"quadrant"`
	DueDate          string          `json:"dueDate,omitempty"`
	DueAllDay        bool            `json:"dueAllDay"`
	HasNotes         bool            `json:"hasNotes"`
	NoteSnippet      string          `json:"noteSnippet,omitempty"`
	TagNames         []string        `json:"tagNames"`
	SubtaskCount     int64           `json:"subtaskCount"`
	SubtaskDoneCount int64           `json:"subtaskDoneCount"`
}

// ContextBucket holds a bounded slice of tasks along with full count and truncation flag.
type ContextBucket struct {
	Total     int                  `json:"total"`
	Truncated bool                 `json:"truncated"`
	Items     []ContextTaskSummary `json:"items"`
}

// ContextDayLoad holds a single calendar day's bounded tasks and total load.
type ContextDayLoad struct {
	Date      string               `json:"date"`
	Total     int                  `json:"total"`
	Truncated bool                 `json:"truncated"`
	Items     []ContextTaskSummary `json:"items"`
}

// QuadrantLoad summarizes active tasks by Eisenhower quadrant.
type QuadrantLoad struct {
	Q1 int `json:"q1"`
	Q2 int `json:"q2"`
	Q3 int `json:"q3"`
	Q4 int `json:"q4"`
}

// ActionBatchSummary describes a recorded local AI/CLI batch in history/context views.
type ActionBatchSummary struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Summary     string `json:"summary"`
	OpCount     int    `json:"opCount"`
	CreatedAtMs int64  `json:"createdAtMs"`
	UndoneAtMs  *int64 `json:"undoneAtMs,omitempty"`
}

// WorkspaceContext is the compact snapshot consumed by MCP tools, CLI context, and future in-app AI.
type WorkspaceContext struct {
	TodayDate      string               `json:"todayDate"`
	Timezone       string               `json:"timezone"`
	HorizonDays    int                  `json:"horizonDays"`
	MaxPerBucket   int                  `json:"maxPerBucket"`
	Counts         SidebarCounts        `json:"counts"`
	Lists          []ContextListSummary `json:"lists"`
	Tags           []ContextTagSummary  `json:"tags"`
	QuadrantLoad   QuadrantLoad         `json:"quadrantLoad"`
	Overdue        ContextBucket        `json:"overdue"`
	Today          ContextBucket        `json:"today"`
	Unscheduled    ContextBucket        `json:"unscheduled"`
	UpcomingByDate []ContextDayLoad     `json:"upcomingByDate"`
	RecentBatches  []ActionBatchSummary `json:"recentBatches"`
}

// BuildWorkspaceContext returns a bounded, LLM-friendly snapshot of the local workspace.
func (s *Store) BuildWorkspaceContext(ctx context.Context, opts ContextOptions) (WorkspaceContext, error) {
	nowMs, tzName, loc := resolveClock(opts.NowMs, opts.Timezone)
	horizon := clampInt(opts.HorizonDays, defaultContextHorizonDays, 1, maxContextHorizonDays)
	maxPerBucket := clampInt(opts.MaxPerBucket, defaultMaxPerBucket, 1, maxAllowedPerBucket)
	batchLimit := clampInt(opts.RecentBatchLimit, defaultRecentBatchLimit, 1, 50)

	lists, listNames, tags, tagNames, counts, err := s.loadContextMetadata(ctx, nowMs, tzName)
	if err != nil {
		return WorkspaceContext{}, err
	}
	filter := TaskFilter{View: domain.ViewAll, NowMs: nowMs, Timezone: tzName}
	if opts.ListID != "" {
		filter.View = domain.ViewList
		filter.ListID = opts.ListID
	}
	tasks, err := s.QueryTasks(ctx, filter)
	if err != nil {
		return WorkspaceContext{}, err
	}
	batches, err := s.listRecentBatchesSafe(ctx, batchLimit)
	if err != nil {
		return WorkspaceContext{}, err
	}

	todayDate := formatLocalDate(nowMs, loc)
	upcomingDates := buildUpcomingDateKeys(nowMs, loc, horizon)
	overdue, today, unscheduled, upcoming, quad := bucketContextTasks(tasks, todayDate, upcomingDates, loc, listNames, tagNames, maxPerBucket)

	return WorkspaceContext{
		TodayDate:      todayDate,
		Timezone:       tzName,
		HorizonDays:    horizon,
		MaxPerBucket:   maxPerBucket,
		Counts:         counts,
		Lists:          lists,
		Tags:           tags,
		QuadrantLoad:   quad,
		Overdue:        overdue,
		Today:          today,
		Unscheduled:    unscheduled,
		UpcomingByDate: upcoming,
		RecentBatches:  batches,
	}, nil
}

func (s *Store) loadContextMetadata(
	ctx context.Context,
	nowMs int64,
	tzName string,
) ([]ContextListSummary, map[string]string, []ContextTagSummary, map[string]string, SidebarCounts, error) {
	rawLists, err := s.ListLists(ctx)
	if err != nil {
		return nil, nil, nil, nil, SidebarCounts{}, err
	}
	rawTags, err := s.ListTags(ctx)
	if err != nil {
		return nil, nil, nil, nil, SidebarCounts{}, err
	}
	counts, err := s.SidebarCounts(ctx, nowMs, tzName)
	if err != nil {
		return nil, nil, nil, nil, SidebarCounts{}, err
	}

	lists := make([]ContextListSummary, 0, len(rawLists))
	listNames := make(map[string]string, len(rawLists))
	for _, l := range rawLists {
		listNames[l.ID] = l.Name
		lists = append(lists, ContextListSummary{
			ID:          l.ID,
			Name:        l.Name,
			Color:       l.Color,
			ActiveCount: counts.ByList[l.ID],
		})
	}
	tags := make([]ContextTagSummary, 0, len(rawTags))
	tagNames := make(map[string]string, len(rawTags))
	for _, t := range rawTags {
		tagNames[t.ID] = t.Name
		tags = append(tags, ContextTagSummary{
			ID:          t.ID,
			Name:        t.Name,
			Color:       t.Color,
			ActiveCount: counts.ByTag[t.ID],
		})
	}
	return lists, listNames, tags, tagNames, counts, nil
}

func (s *Store) listRecentBatchesSafe(ctx context.Context, limit int) ([]ActionBatchSummary, error) {
	exists, err := s.hasTable(ctx, "ai_action_batches")
	if err != nil || !exists {
		return []ActionBatchSummary{}, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, source, summary, op_count, created_at_ms, undone_at_ms
		FROM ai_action_batches
		ORDER BY created_at_ms DESC, id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list recent action batches: %w", err)
	}
	out := make([]ActionBatchSummary, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, ActionBatchSummary{
			ID:          asString(r[0]),
			Source:      asString(r[1]),
			Summary:     asString(r[2]),
			OpCount:     int(asInt64(r[3])),
			CreatedAtMs: asInt64(r[4]),
			UndoneAtMs:  asInt64Ptr(r[5]),
		})
	}
	return out, nil
}

func (s *Store) hasTable(ctx context.Context, name string) (bool, error) {
	rows, err := s.db.Query(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?`, name)
	if err != nil {
		return false, err
	}
	return len(rows.Values) > 0, nil
}

func bucketContextTasks(
	tasks []TaskView,
	todayDate string,
	upcomingDates []string,
	loc *time.Location,
	listNames, tagNames map[string]string,
	maxPerBucket int,
) (overdue, today, unscheduled ContextBucket, upcoming []ContextDayLoad, quad QuadrantLoad) {
	overdue.Items = []ContextTaskSummary{}
	today.Items = []ContextTaskSummary{}
	unscheduled.Items = []ContextTaskSummary{}
	upcomingIndex := make(map[string]int, len(upcomingDates))
	upcoming = make([]ContextDayLoad, len(upcomingDates))
	for i, d := range upcomingDates {
		upcomingIndex[d] = i
		upcoming[i] = ContextDayLoad{Date: d, Items: []ContextTaskSummary{}}
	}

	for _, tv := range tasks {
		if tv.Status == domain.StatusDone || tv.Status == domain.StatusWontDo {
			continue
		}
		addQuadrantLoad(&quad, tv.Priority)
		item := toContextTaskSummary(tv, loc, listNames, tagNames)
		if tv.DueAtMs == nil {
			appendBounded(&unscheduled, item, maxPerBucket)
			continue
		}
		dueDay := formatLocalDate(*tv.DueAtMs, loc)
		switch {
		case dueDay < todayDate:
			appendBounded(&overdue, item, maxPerBucket)
		case dueDay == todayDate:
			appendBounded(&today, item, maxPerBucket)
		default:
			if idx, ok := upcomingIndex[dueDay]; ok {
				appendBoundedDay(&upcoming[idx], item, maxPerBucket)
			}
		}
	}
	return overdue, today, unscheduled, upcoming, quad
}

func toContextTaskSummary(tv TaskView, loc *time.Location, listNames, tagNames map[string]string) ContextTaskSummary {
	summary := ContextTaskSummary{
		ID:               tv.ID,
		Title:            tv.Title,
		ListID:           tv.ListID,
		Priority:         tv.Priority,
		Quadrant:         tv.Priority.Quadrant(),
		DueAllDay:        tv.DueAllDay,
		HasNotes:         strings.TrimSpace(tv.Notes) != "",
		NoteSnippet:      compactNoteSnippet(tv.Notes),
		TagNames:         make([]string, 0, len(tv.TagIDs)),
		SubtaskCount:     tv.SubtaskCount,
		SubtaskDoneCount: tv.SubtaskDoneCount,
	}
	if tv.ListID != nil {
		summary.ListName = listNames[*tv.ListID]
	}
	if tv.DueAtMs != nil {
		summary.DueDate = formatDueDateOrTime(*tv.DueAtMs, tv.DueAllDay, loc)
	}
	for _, tid := range tv.TagIDs {
		if name, ok := tagNames[tid]; ok {
			summary.TagNames = append(summary.TagNames, name)
		}
	}
	return summary
}

func resolveClock(nowMs int64, tzName string) (int64, string, *time.Location) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	loc := domain.ResolveLocation(tzName)
	resolvedTZ := tzName
	if strings.TrimSpace(resolvedTZ) == "" {
		resolvedTZ = loc.String()
	}
	return nowMs, resolvedTZ, loc
}

func clampInt(val, def, minV, maxV int) int {
	if val <= 0 {
		return def
	}
	return max(minV, min(val, maxV))
}

func formatLocalDate(ms int64, loc *time.Location) string {
	return time.UnixMilli(ms).In(loc).Format("2006-01-02")
}

func formatDueDateOrTime(ms int64, allDay bool, loc *time.Location) string {
	t := time.UnixMilli(ms).In(loc)
	if allDay {
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04")
}

func localMidnight(ms int64, loc *time.Location) time.Time {
	t := time.UnixMilli(ms).In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

func buildUpcomingDateKeys(nowMs int64, loc *time.Location, horizon int) []string {
	base := time.UnixMilli(nowMs).In(loc)
	out := make([]string, horizon)
	for i := 0; i < horizon; i++ {
		out[i] = time.Date(base.Year(), base.Month(), base.Day()+1+i, 12, 0, 0, 0, loc).Format("2006-01-02")
	}
	return out
}

func addQuadrantLoad(q *QuadrantLoad, p domain.Priority) {
	switch p.Quadrant() {
	case 1:
		q.Q1++
	case 2:
		q.Q2++
	case 3:
		q.Q3++
	default:
		q.Q4++
	}
}

func appendBounded(b *ContextBucket, item ContextTaskSummary, limit int) {
	b.Total++
	if len(b.Items) < limit {
		b.Items = append(b.Items, item)
	} else {
		b.Truncated = true
	}
}

func appendBoundedDay(d *ContextDayLoad, item ContextTaskSummary, limit int) {
	d.Total++
	if len(d.Items) < limit {
		d.Items = append(d.Items, item)
	} else {
		d.Truncated = true
	}
}

func compactNoteSnippet(notes string) string {
	collapsed := strings.Join(strings.Fields(notes), " ")
	if collapsed == "" {
		return ""
	}
	runes := []rune(collapsed)
	if len(runes) <= maxNoteSnippetRunes {
		return collapsed
	}
	return string(runes[:maxNoteSnippetRunes-1]) + "…"
}
