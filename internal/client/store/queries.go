package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/futuretea/tickgo/internal/domain"
)

// TaskFilter specifies smart view, list, tag, search, and completion visibility filters.
type TaskFilter struct {
	View             domain.SmartView `json:"view"`
	ListID           string           `json:"listId,omitempty"`
	TagID            string           `json:"tagId,omitempty"`
	SearchQuery      string           `json:"searchQuery,omitempty"`
	IncludeCompleted bool             `json:"includeCompleted,omitempty"`
	NowMs            int64            `json:"nowMs,omitempty"`
	Timezone         string           `json:"timezone,omitempty"`
}

// TaskView enriches a Task with its tag IDs and subtask progress counters.
type TaskView struct {
	domain.Task
	TagIDs           []string `json:"tagIds"`
	SubtaskCount     int64    `json:"subtaskCount"`
	SubtaskDoneCount int64    `json:"subtaskDoneCount"`
}

// TaskDetail holds a single task view along with its ordered checklist subtasks.
type TaskDetail struct {
	TaskView
	Subtasks []domain.Subtask `json:"subtasks"`
}

// SidebarCounts provides live badge counts for smart views, custom lists, and tags.
type SidebarCounts struct {
	Inbox     int64            `json:"inbox"`
	Today     int64            `json:"today"`
	Next7Days int64            `json:"next7Days"`
	All       int64            `json:"all"`
	Completed int64            `json:"completed"`
	ByList    map[string]int64 `json:"byList"`
	ByTag     map[string]int64 `json:"byTag"`
}

// FocusSessionRow carries a read-only focus session projection joined with its task title.
type FocusSessionRow struct {
	TaskID      *string
	TaskListID  *string
	TaskTitle   string
	ActualSec   int64
	StartedAtMs int64
	Status      domain.FocusStatus
}

// ListCompletedTasksSince returns non-deleted completed tasks since startMs (capped at 200 rows).
func (s *Store) ListCompletedTasksSince(ctx context.Context, startMs int64, limit int) ([]domain.Task, error) {
	return s.ListCompletedTasksInListSince(ctx, startMs, "", limit)
}

// ListCompletedTasksInListSince returns non-deleted completed tasks since startMs, optionally filtered by active listID before limit.
func (s *Store) ListCompletedTasksInListSince(ctx context.Context, startMs int64, listID string, limit int) ([]domain.Task, error) {
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	listID = strings.TrimSpace(listID)
	whereList := ""
	args := []any{startMs}
	if listID != "" {
		whereList = " AND l.id = ?"
		args = append(args, listID)
	}
	args = append(args, limit)
	rows, err := s.db.Query(ctx, `
		SELECT t.id, l.id, t.title, t.priority, t.due_at_ms, t.due_all_day, COALESCE(t.completed_at_ms, t.updated_at_ms)
		FROM tasks t
		`+activeListJoinSQL+`
		WHERE t.deleted_at_ms IS NULL AND t.status = 'done' AND COALESCE(t.completed_at_ms, t.updated_at_ms) >= ?`+whereList+`
		ORDER BY COALESCE(t.completed_at_ms, t.updated_at_ms) DESC, t.id DESC
		LIMIT ?
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("query completed tasks for review: %w", err)
	}
	out := make([]domain.Task, 0, len(rows.Values))
	for _, r := range rows.Values {
		compMs := asInt64(r[6])
		out = append(out, domain.Task{
			ID:            asString(r[0]),
			ListID:        asStringPtr(r[1]),
			Title:         asString(r[2]),
			Status:        domain.StatusDone,
			Priority:      domain.Priority(asInt64(r[3])),
			DueAtMs:       asInt64Ptr(r[4]),
			DueAllDay:     asInt64(r[5]) != 0,
			CompletedAtMs: &compMs,
		})
	}
	return out, nil
}

// ListFocusSessionsWithTitleSince returns non-deleted focus sessions with positive duration since startMs.
func (s *Store) ListFocusSessionsWithTitleSince(ctx context.Context, startMs int64) ([]FocusSessionRow, error) {
	rows, err := s.db.Query(ctx, `
		SELECT f.task_id, l.id, COALESCE(t.title, ''), f.actual_sec, f.started_at_ms, f.status
		FROM focus_sessions f
		LEFT JOIN tasks t ON t.id = f.task_id
		`+activeListJoinSQL+`
		WHERE f.deleted_at_ms IS NULL AND f.started_at_ms >= ? AND f.actual_sec > 0
		ORDER BY f.started_at_ms DESC
	`, startMs)
	if err != nil {
		return nil, fmt.Errorf("query review focus sessions: %w", err)
	}
	out := make([]FocusSessionRow, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, FocusSessionRow{
			TaskID:      asStringPtr(r[0]),
			TaskListID:  asStringPtr(r[1]),
			TaskTitle:   asString(r[2]),
			ActualSec:   asInt64(r[3]),
			StartedAtMs: asInt64(r[4]),
			Status:      domain.FocusStatus(asString(r[5])),
		})
	}
	return out, nil
}

// ListActiveTodoTasks returns non-deleted active todo tasks (excluding done and wont_do).
func (s *Store) ListActiveTodoTasks(ctx context.Context) ([]domain.Task, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, l.id, t.title, t.priority, t.due_at_ms, t.due_all_day, t.created_at_ms
		FROM tasks t
		`+activeListJoinSQL+`
		WHERE t.deleted_at_ms IS NULL AND t.status = 'todo'
	`)
	if err != nil {
		return nil, fmt.Errorf("query stalled todo tasks: %w", err)
	}
	out := make([]domain.Task, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Task{
			ID:          asString(r[0]),
			ListID:      asStringPtr(r[1]),
			Title:       asString(r[2]),
			Status:      domain.StatusTodo,
			Priority:    domain.Priority(asInt64(r[3])),
			DueAtMs:     asInt64Ptr(r[4]),
			DueAllDay:   asInt64(r[5]) != 0,
			CreatedAtMs: asInt64(r[6]),
		})
	}
	return out, nil
}

// QueryTasks returns hydrated task views matching filter.
func (s *Store) QueryTasks(ctx context.Context, f TaskFilter) ([]TaskView, error) {
	nowMs := f.NowMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}

	whereSQL, orderBy, args := buildTaskFilterClause(f, nowMs)
	query := `
		SELECT ` + s.taskSelectColsWithActiveList() + `
		FROM tasks t
		` + activeListJoinSQL + `
		WHERE ` + whereSQL + `
		ORDER BY ` + orderBy

	var out []TaskView
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		rows, err := tx.Query(query, args...)
		if err != nil {
			return err
		}
		tasks := make([]domain.Task, 0, len(rows.Values))
		for _, r := range rows.Values {
			tasks = append(tasks, scanTask(r))
		}
		out, err = hydrateTaskViewsTx(tx, tasks)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("query tasks: %w", err)
	}
	return out, nil
}

func buildTaskFilterClause(f TaskFilter, nowMs int64) (whereSQL, orderBy string, args []any) {
	conds := []string{"t.deleted_at_ms IS NULL"}
	conds, args = appendViewCondition(conds, args, f, nowMs)
	if f.View != domain.ViewList && f.ListID != "" {
		conds = append(conds, "l.id = ?")
		args = append(args, f.ListID)
	}
	if f.View != domain.ViewTag && f.TagID != "" {
		conds = append(conds, `EXISTS (
			SELECT 1 FROM task_tags tt
			JOIN tags g ON g.id = tt.tag_id AND g.deleted_at_ms IS NULL
			WHERE tt.task_id = t.id AND tt.tag_id = ? AND tt.deleted_at_ms IS NULL
		)`)
		args = append(args, f.TagID)
	}
	if f.View != domain.ViewCompleted && !f.IncludeCompleted {
		conds = append(conds, "t.status = 'todo'")
	}
	conds, args = appendSearchCondition(conds, args, f.SearchQuery)

	orderBy = `
		CASE WHEN t.status = 'todo' THEN 0 ELSE 1 END ASC,
		t.priority DESC,
		CASE WHEN t.due_at_ms IS NULL THEN 1 ELSE 0 END ASC,
		t.due_at_ms ASC,
		t.created_at_ms DESC`
	if f.View == domain.ViewCompleted {
		orderBy = `COALESCE(t.completed_at_ms, t.updated_at_ms) DESC, t.id DESC`
	}
	return strings.Join(conds, " AND "), orderBy, args
}

func appendViewCondition(conds []string, args []any, f TaskFilter, nowMs int64) ([]string, []any) {
	switch f.View {
	case domain.ViewInbox:
		return append(conds, "l.id IS NULL"), args
	case domain.ViewToday:
		endToday := domain.EndOfDayMs(nowMs, f.Timezone, 0)
		return append(conds, "t.due_at_ms IS NOT NULL AND t.due_at_ms <= ?"), append(args, endToday)
	case domain.ViewNext7Days:
		end7 := domain.EndOfDayMs(nowMs, f.Timezone, 6)
		return append(conds, "t.due_at_ms IS NOT NULL AND t.due_at_ms <= ?"), append(args, end7)
	case domain.ViewCompleted:
		return append(conds, "t.status IN ('done', 'wont_do')"), args
	case domain.ViewList:
		return append(conds, "l.id = ?"), append(args, f.ListID)
	case domain.ViewTag:
		return append(conds, `EXISTS (
			SELECT 1 FROM task_tags tt
			JOIN tags g ON g.id = tt.tag_id AND g.deleted_at_ms IS NULL
			WHERE tt.task_id = t.id AND tt.tag_id = ? AND tt.deleted_at_ms IS NULL
		)`), append(args, f.TagID)
	default:
		return conds, args
	}
}

func appendSearchCondition(conds []string, args []any, rawQuery string) ([]string, []any) {
	tokens := strings.Fields(rawQuery)
	if len(tokens) == 0 {
		return conds, args
	}

	likeParts := make([]string, 0, len(tokens))
	likeArgs := make([]any, 0, len(tokens)*2)
	for _, tok := range tokens {
		pat := "%" + escapeLike(tok) + "%"
		likeParts = append(likeParts, `(t.title LIKE ? ESCAPE '\' OR t.notes LIKE ? ESCAPE '\')`)
		likeArgs = append(likeArgs, pat, pat)
	}
	likeClause := strings.Join(likeParts, " AND ")

	if ftsQuery := buildFTSPrefixQuery(tokens); ftsQuery != "" {
		return append(conds, `(
			t.id IN (SELECT task_id FROM tasks_fts WHERE tasks_fts MATCH ?)
			OR (`+likeClause+`)
		)`), append(append(args, ftsQuery), likeArgs...)
	}
	return append(conds, `(`+likeClause+`)`), append(args, likeArgs...)
}

// GetTaskDetail returns a single task with its tags and ordered subtasks.
func (s *Store) GetTaskDetail(ctx context.Context, id string) (TaskDetail, error) {
	var detail TaskDetail
	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		task, err := getTaskWithColsTx(tx, id, s.hasTimeBlockCols)
		if err != nil {
			return err
		}
		views, err := hydrateTaskViewsTx(tx, []domain.Task{task})
		if err != nil {
			return err
		}
		subRows, err := tx.Query(
			`SELECT id, task_id, title, done, sort_order, updated_at_ms, updated_by_device, deleted_at_ms, server_seq
			FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL ORDER BY sort_order ASC, id ASC`,
			id,
		)
		if err != nil {
			return err
		}
		subs := make([]domain.Subtask, 0, len(subRows.Values))
		for _, r := range subRows.Values {
			subs = append(subs, scanSubtask(r))
		}
		detail = TaskDetail{
			TaskView: views[0],
			Subtasks: subs,
		}
		return nil
	})
	if err != nil {
		return TaskDetail{}, fmt.Errorf("get task detail: %w", err)
	}
	return detail, nil
}

// SidebarCounts computes active task counts for all smart views, lists, and tags in one transaction.
func (s *Store) SidebarCounts(ctx context.Context, nowMs int64, tzName string) (SidebarCounts, error) {
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}
	endToday := domain.EndOfDayMs(nowMs, tzName, 0)
	end7 := domain.EndOfDayMs(nowMs, tzName, 6)

	counts := SidebarCounts{
		ByList: make(map[string]int64),
		ByTag:  make(map[string]int64),
	}

	err := s.db.TransactionFunc(ctx, func(tx *sqlite.Tx) error {
		r, err := tx.Query(`
			SELECT
				COALESCE(SUM(CASE WHEN t.status = 'todo' AND l.id IS NULL THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN t.status = 'todo' AND t.due_at_ms IS NOT NULL AND t.due_at_ms <= ? THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN t.status = 'todo' AND t.due_at_ms IS NOT NULL AND t.due_at_ms <= ? THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN t.status = 'todo' THEN 1 ELSE 0 END), 0),
				COALESCE(SUM(CASE WHEN t.status IN ('done', 'wont_do') THEN 1 ELSE 0 END), 0)
			FROM tasks t
			`+activeListJoinSQL+`
			WHERE t.deleted_at_ms IS NULL
		`, endToday, end7)
		if err != nil {
			return err
		}
		if len(r.Values) > 0 {
			row := r.Values[0]
			counts.Inbox = asInt64(row[0])
			counts.Today = asInt64(row[1])
			counts.Next7Days = asInt64(row[2])
			counts.All = asInt64(row[3])
			counts.Completed = asInt64(row[4])
		}

		listRows, err := tx.Query(`
			SELECT l.id, COUNT(*)
			FROM tasks t
			JOIN lists l ON l.id = t.list_id AND l.deleted_at_ms IS NULL
			WHERE t.deleted_at_ms IS NULL AND t.status = 'todo'
			GROUP BY l.id
		`)
		if err != nil {
			return err
		}
		for _, row := range listRows.Values {
			counts.ByList[asString(row[0])] = asInt64(row[1])
		}

		tagRows, err := tx.Query(`
			SELECT tt.tag_id, COUNT(*)
			FROM task_tags tt
			JOIN tasks t ON t.id = tt.task_id
			JOIN tags g ON g.id = tt.tag_id
			WHERE tt.deleted_at_ms IS NULL AND t.deleted_at_ms IS NULL AND g.deleted_at_ms IS NULL AND t.status = 'todo'
			GROUP BY tt.tag_id
		`)
		if err != nil {
			return err
		}
		for _, row := range tagRows.Values {
			counts.ByTag[asString(row[0])] = asInt64(row[1])
		}
		return nil
	})
	return counts, err
}

func hydrateTaskViewsTx(tx *sqlite.Tx, tasks []domain.Task) ([]TaskView, error) {
	views := make([]TaskView, len(tasks))
	if len(tasks) == 0 {
		return views, nil
	}

	placeholders := make([]string, len(tasks))
	args := make([]any, len(tasks))
	indexByID := make(map[string]int, len(tasks))
	for i, t := range tasks {
		placeholders[i] = "?"
		args[i] = t.ID
		indexByID[t.ID] = i
		views[i] = TaskView{
			Task:   t,
			TagIDs: []string{},
		}
	}
	inClause := strings.Join(placeholders, ",")

	tagRows, err := tx.Query(
		`SELECT tt.task_id, tt.tag_id
		FROM task_tags tt
		JOIN tags g ON g.id = tt.tag_id AND g.deleted_at_ms IS NULL
		WHERE tt.deleted_at_ms IS NULL AND tt.task_id IN (`+inClause+`)
		ORDER BY tt.tag_id ASC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	for _, r := range tagRows.Values {
		if idx, ok := indexByID[asString(r[0])]; ok {
			views[idx].TagIDs = append(views[idx].TagIDs, asString(r[1]))
		}
	}

	subRows, err := tx.Query(
		`SELECT task_id, COUNT(*), COALESCE(SUM(CASE WHEN done != 0 THEN 1 ELSE 0 END), 0)
		FROM subtasks WHERE deleted_at_ms IS NULL AND task_id IN (`+inClause+`)
		GROUP BY task_id`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	for _, r := range subRows.Values {
		if idx, ok := indexByID[asString(r[0])]; ok {
			views[idx].SubtaskCount = asInt64(r[1])
			views[idx].SubtaskDoneCount = asInt64(r[2])
		}
	}
	return views, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func buildFTSPrefixQuery(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if !isASCIIAlnumToken(tok) {
			return ""
		}
		parts = append(parts, `"`+tok+`"*`)
	}
	return strings.Join(parts, " AND ")
}

func isASCIIAlnumToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}
