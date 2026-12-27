package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/platform"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

// DataChanged notifies all open windows when tasks, lists, tags, or subtasks mutate.
var DataChanged = mygo.NewEvent[DataChangedEvent]("data:changed")

// DataChangedEvent identifies which domain slice changed.
type DataChangedEvent struct {
	Scope string `json:"scope"`
	AtMs  int64  `json:"atMs"`
}

// MutationNotifier is an optional hook invoked whenever local SQLite data is mutated by the user.
type MutationNotifier func()

func emitDataChanged(scope string, onMutate MutationNotifier) {
	_ = DataChanged.Broadcast(DataChangedEvent{
		Scope: scope,
		AtMs:  time.Now().UnixMilli(),
	})
	if onMutate != nil {
		onMutate()
	}
}

// TaskService exposes task, subtask, tag-assignment, quick-add, and sidebar count operations to the WebView.
type TaskService struct {
	store    *store.Store
	shell    platform.Shell
	onMutate MutationNotifier
}

// NewTaskService constructs a TaskService backed by the local SQLite store.
func NewTaskService(st *store.Store, sh platform.Shell, onMutate MutationNotifier) *TaskService {
	if sh == nil {
		sh = platform.NoopShell{}
	}
	return &TaskService{store: st, shell: sh, onMutate: onMutate}
}

// Query returns hydrated tasks matching the given smart view, list, tag, or search filter.
func (s *TaskService) Query(ctx context.Context, filter store.TaskFilter) ([]store.TaskView, error) {
	return s.store.QueryTasks(ctx, filter)
}

// GetDetail returns a single task with its tag IDs and ordered subtasks.
func (s *TaskService) GetDetail(ctx context.Context, id string) (store.TaskDetail, error) {
	return s.store.GetTaskDetail(ctx, id)
}

// Create creates a new local task and broadcasts a data change event.
func (s *TaskService) Create(ctx context.Context, in store.TaskCreateInput) (domain.Task, error) {
	task, err := s.store.CreateTaskWithInput(ctx, in)
	if err != nil {
		return domain.Task{}, err
	}
	emitDataChanged("tasks", s.onMutate)
	return task, nil
}

// Update applies partial edits to an existing task.
func (s *TaskService) Update(ctx context.Context, id string, in store.TaskUpdateInput) (domain.Task, error) {
	task, err := s.store.UpdateTask(ctx, id, in)
	if err != nil {
		return domain.Task{}, err
	}
	emitDataChanged("tasks", s.onMutate)
	return task, nil
}

// ToggleComplete marks a task done/todo and spawns the next occurrence when recurring.
func (s *TaskService) ToggleComplete(ctx context.Context, id, timezone string) (store.ToggleCompleteResult, error) {
	res, err := s.store.ToggleTaskComplete(ctx, id, timezone)
	if err != nil {
		return store.ToggleCompleteResult{}, err
	}
	if res.Task.Status == domain.StatusDone {
		s.shell.HapticSuccess()
	} else {
		s.shell.HapticSelection()
	}
	emitDataChanged("tasks", s.onMutate)
	return res, nil
}

// QuickAddContextInput carries raw quick-add text plus optional active-view defaults
// applied whenever the user did not specify an overriding inline token.
type QuickAddContextInput struct {
	RawText          string          `json:"rawText"`
	Timezone         string          `json:"timezone"`
	DefaultListID    *string         `json:"defaultListId,omitempty"`
	DefaultPriority  domain.Priority `json:"defaultPriority"`
	DefaultDueAtMs   *int64          `json:"defaultDueAtMs,omitempty"`
	DefaultDueAllDay bool            `json:"defaultDueAllDay"`
	DefaultTagIDs    []string        `json:"defaultTagIds,omitempty"`
}

// QuickAdd parses inline quick-add syntax (!高/#标签/今天/明天), persists the task, and broadcasts updates.
func (s *TaskService) QuickAdd(ctx context.Context, rawText, timezone string) (domain.Task, error) {
	return s.QuickAddInContext(ctx, QuickAddContextInput{
		RawText:  rawText,
		Timezone: timezone,
	})
}

// QuickAddInContext parses inline quick-add syntax while inheriting active view defaults
// (list, priority, due date, tags) when not overridden by inline tokens.
func (s *TaskService) QuickAddInContext(ctx context.Context, in QuickAddContextInput) (domain.Task, error) {
	parsed := domain.ParseQuickAdd(in.RawText, time.Now().UnixMilli(), in.Timezone)
	if _, err := domain.ValidateTaskTitle(parsed.Title); err != nil {
		return domain.Task{}, err
	}

	tagIDs := make([]string, 0, len(in.DefaultTagIDs)+len(parsed.TagNames))
	seenTagID := make(map[string]bool, len(in.DefaultTagIDs)+len(parsed.TagNames))
	for _, id := range in.DefaultTagIDs {
		if id != "" && !seenTagID[id] {
			seenTagID[id] = true
			tagIDs = append(tagIDs, id)
		}
	}
	for _, name := range parsed.TagNames {
		tag, err := s.store.CreateTag(ctx, store.TagInput{Name: name})
		if err != nil {
			return domain.Task{}, err
		}
		if !seenTagID[tag.ID] {
			seenTagID[tag.ID] = true
			tagIDs = append(tagIDs, tag.ID)
		}
	}

	priority := parsed.Priority
	if priority == domain.PriorityNone && in.DefaultPriority != domain.PriorityNone {
		priority = in.DefaultPriority
	}
	dueAtMs := parsed.DueAtMs
	dueAllDay := parsed.DueAllDay
	if dueAtMs == nil && in.DefaultDueAtMs != nil {
		dueAtMs = in.DefaultDueAtMs
		dueAllDay = in.DefaultDueAllDay
	}

	task, err := s.store.CreateTaskWithInput(ctx, store.TaskCreateInput{
		ListID:    in.DefaultListID,
		Title:     parsed.Title,
		Priority:  priority,
		DueAtMs:   dueAtMs,
		DueAllDay: dueAllDay,
		DueTZ:     in.Timezone,
		TagIDs:    tagIDs,
	})
	if err != nil {
		return domain.Task{}, err
	}
	s.shell.HapticSuccess()
	emitDataChanged("tasks", s.onMutate)
	return task, nil
}

// HideQuickAdd hides the desktop floating quick-add panel if active.
func (s *TaskService) HideQuickAdd() {
	s.shell.HideQuickAdd()
}

// Delete soft-deletes a task.
func (s *TaskService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteTask(ctx, id); err != nil {
		return err
	}
	emitDataChanged("tasks", s.onMutate)
	return nil
}

// SetTags reconciles a task's assigned tag IDs.
func (s *TaskService) SetTags(ctx context.Context, taskID string, tagIDs []string) error {
	if err := s.store.SetTaskTags(ctx, taskID, tagIDs); err != nil {
		return err
	}
	emitDataChanged("tasks", s.onMutate)
	return nil
}

// CreateSubtask adds a checklist item under taskID.
func (s *TaskService) CreateSubtask(ctx context.Context, taskID, title string) (domain.Subtask, error) {
	sub, err := s.store.CreateSubtask(ctx, taskID, title)
	if err != nil {
		return domain.Subtask{}, err
	}
	emitDataChanged("subtasks", s.onMutate)
	return sub, nil
}

// ToggleSubtask flips a subtask's completion state.
func (s *TaskService) ToggleSubtask(ctx context.Context, id string) (domain.Subtask, error) {
	sub, err := s.store.ToggleSubtask(ctx, id)
	if err != nil {
		return domain.Subtask{}, err
	}
	emitDataChanged("subtasks", s.onMutate)
	return sub, nil
}

// UpdateSubtaskTitle renames a subtask.
func (s *TaskService) UpdateSubtaskTitle(ctx context.Context, id, title string) (domain.Subtask, error) {
	sub, err := s.store.UpdateSubtaskTitle(ctx, id, title)
	if err != nil {
		return domain.Subtask{}, err
	}
	emitDataChanged("subtasks", s.onMutate)
	return sub, nil
}

// DeleteSubtask soft-deletes a subtask.
func (s *TaskService) DeleteSubtask(ctx context.Context, id string) error {
	if err := s.store.DeleteSubtask(ctx, id); err != nil {
		return err
	}
	emitDataChanged("subtasks", s.onMutate)
	return nil
}

// SidebarCounts returns active counts for smart views, lists, and tags.
func (s *TaskService) SidebarCounts(ctx context.Context, nowMs int64, timezone string) (store.SidebarCounts, error) {
	return s.store.SidebarCounts(ctx, nowMs, timezone)
}

// ListService exposes custom list CRUD to the WebView.
type ListService struct {
	store    *store.Store
	onMutate MutationNotifier
}

// NewListService constructs a ListService backed by the local SQLite store.
func NewListService(st *store.Store, onMutate MutationNotifier) *ListService {
	return &ListService{store: st, onMutate: onMutate}
}

// List returns all active custom lists.
func (s *ListService) List(ctx context.Context) ([]domain.List, error) {
	return s.store.ListLists(ctx)
}

// Create adds a custom list.
func (s *ListService) Create(ctx context.Context, in store.ListInput) (domain.List, error) {
	list, err := s.store.CreateList(ctx, in)
	if err != nil {
		return domain.List{}, err
	}
	emitDataChanged("lists", s.onMutate)
	return list, nil
}

// Update modifies a custom list.
func (s *ListService) Update(ctx context.Context, id string, in store.ListInput) (domain.List, error) {
	list, err := s.store.UpdateList(ctx, id, in)
	if err != nil {
		return domain.List{}, err
	}
	emitDataChanged("lists", s.onMutate)
	return list, nil
}

// Delete soft-deletes a custom list and returns its tasks to Inbox.
func (s *ListService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteList(ctx, id); err != nil {
		return err
	}
	emitDataChanged("lists", s.onMutate)
	return nil
}

// TagService exposes tag CRUD to the WebView.
type TagService struct {
	store    *store.Store
	onMutate MutationNotifier
}

// NewTagService constructs a TagService backed by the local SQLite store.
func NewTagService(st *store.Store, onMutate MutationNotifier) *TagService {
	return &TagService{store: st, onMutate: onMutate}
}

// List returns all active tags.
func (s *TagService) List(ctx context.Context) ([]domain.Tag, error) {
	return s.store.ListTags(ctx)
}

// Create adds a tag or returns an existing case-insensitive match.
func (s *TagService) Create(ctx context.Context, in store.TagInput) (domain.Tag, error) {
	tag, err := s.store.CreateTag(ctx, in)
	if err != nil {
		return domain.Tag{}, err
	}
	emitDataChanged("tags", s.onMutate)
	return tag, nil
}

// Update renames or recolors a tag.
func (s *TagService) Update(ctx context.Context, id string, in store.TagInput) (domain.Tag, error) {
	tag, err := s.store.UpdateTag(ctx, id, in)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return domain.Tag{}, errors.New("标签名称已存在")
		}
		return domain.Tag{}, err
	}
	emitDataChanged("tags", s.onMutate)
	return tag, nil
}

// Delete soft-deletes a tag and its task associations.
func (s *TagService) Delete(ctx context.Context, id string) error {
	if err := s.store.DeleteTag(ctx, id); err != nil {
		return err
	}
	emitDataChanged("tags", s.onMutate)
	return nil
}
