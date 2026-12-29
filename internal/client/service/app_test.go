package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/futuretea/tickgo/internal/client/ai"
	"github.com/futuretea/tickgo/internal/client/pomodoro"
	"github.com/futuretea/tickgo/internal/client/secrets"
	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/client/syncer"
	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/server/api"
	serverstore "github.com/futuretea/tickgo/internal/server/store"
)

type recordingShell struct {
	mu              sync.Mutex
	hapticSuccess   int
	hapticSelection int
	hideQuickAdd    int
}

func (r *recordingShell) Setup(*mygo.Window, *pomodoro.Engine) {}
func (r *recordingShell) SetTrayTitle(string)                  {}
func (r *recordingShell) ToggleQuickAdd()                      {}
func (r *recordingShell) HideQuickAdd() {
	r.mu.Lock()
	r.hideQuickAdd++
	r.mu.Unlock()
}
func (r *recordingShell) Notify(string, string, string) {}
func (r *recordingShell) HapticSuccess() {
	r.mu.Lock()
	r.hapticSuccess++
	r.mu.Unlock()
}
func (r *recordingShell) HapticSelection() {
	r.mu.Lock()
	r.hapticSelection++
	r.mu.Unlock()
}
func (r *recordingShell) RunBackgroundTask(_ string, fn func()) {
	if fn != nil {
		fn()
	}
}
func (r *recordingShell) Close() {}

type serviceHarness struct {
	bundle    *Bundle
	shell     *recordingShell
	serverURL string
	store     *store.Store
}

func newServiceHarness(t *testing.T) *serviceHarness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())

	clientStore, err := store.Open(ctx, ":memory:")
	if err != nil {
		cancel()
		t.Fatalf("open client store: %v", err)
	}

	srvStore, err := serverstore.Open(ctx, ":memory:")
	if err != nil {
		_ = clientStore.Close()
		cancel()
		t.Fatalf("open server store: %v", err)
	}

	secret, err := srvStore.EnsureJWTSecret(ctx)
	if err != nil {
		_ = srvStore.Close()
		_ = clientStore.Close()
		cancel()
		t.Fatalf("EnsureJWTSecret: %v", err)
	}
	handler, err := api.New(srvStore, api.Config{
		Version:           "0.1.0-test",
		AllowRegistration: true,
		JWTSecret:         secret,
		DisableRateLimit:  true,
	})
	if err != nil {
		_ = srvStore.Close()
		_ = clientStore.Close()
		cancel()
		t.Fatalf("api.New: %v", err)
	}
	httpSrv := httptest.NewServer(handler)

	shell := &recordingShell{}
	pomoEng := pomodoro.NewEngine(pomodoro.DefaultConfig(), nil, pomodoro.Callbacks{})
	sec := secrets.NewMemorySecrets()
	syncEng := syncer.New(ctx, clientStore, sec, syncer.Callbacks{})
	aiEng := ai.NewEngine(clientStore, sec, nil)
	bundle := NewBundle("0.1.0-test")
	Attach(bundle, clientStore, shell, pomoEng, syncEng, aiEng)

	t.Cleanup(func() {
		cancel()
		syncEng.Close()
		pomoEng.Close()
		httpSrv.Close()
		_ = srvStore.Close()
		_ = clientStore.Close()
	})

	return &serviceHarness{
		bundle:    bundle,
		shell:     shell,
		serverURL: httpSrv.URL,
		store:     clientStore,
	}
}

func TestServiceListsTagsTasksAndSubtasks(t *testing.T) {
	h := newServiceHarness(t)
	ctx := context.Background()

	list, err := h.bundle.Lists.Create(ctx, store.ListInput{Name: "Personal", Color: "#6366f1"})
	if err != nil {
		t.Fatalf("ListService.Create failed: %v", err)
	}
	updatedList, err := h.bundle.Lists.Update(ctx, list.ID, store.ListInput{Name: "Work", Color: "#ef4444"})
	if err != nil || updatedList.Name != "Work" {
		t.Fatalf("ListService.Update = (%+v, %v)", updatedList, err)
	}
	lists, err := h.bundle.Lists.List(ctx)
	if err != nil || len(lists) != 1 || lists[0].Name != "Work" {
		t.Fatalf("ListService.List = (%+v, %v)", lists, err)
	}

	tag, err := h.bundle.Tags.Create(ctx, store.TagInput{Name: "Focus"})
	if err != nil {
		t.Fatalf("TagService.Create failed: %v", err)
	}
	renamedTag, err := h.bundle.Tags.Update(ctx, tag.ID, store.TagInput{Name: "DeepWork"})
	if err != nil || renamedTag.Name != "DeepWork" {
		t.Fatalf("TagService.Update = (%+v, %v)", renamedTag, err)
	}
	otherTag, err := h.bundle.Tags.Create(ctx, store.TagInput{Name: "Existing"})
	if err != nil {
		t.Fatalf("TagService.Create(Existing) failed: %v", err)
	}
	if _, err := h.bundle.Tags.Update(ctx, otherTag.ID, store.TagInput{Name: "deepwork"}); err == nil || err.Error() != "标签名称已存在" {
		t.Fatalf("expected friendly duplicate tag error, got %v", err)
	}
	if err := h.bundle.Tags.Delete(ctx, otherTag.ID); err != nil {
		t.Fatalf("TagService.Delete(Existing) failed: %v", err)
	}

	task, err := h.bundle.Tasks.Create(ctx, store.TaskCreateInput{
		ListID:   &list.ID,
		Title:    "Ship UX polish",
		Priority: domain.PriorityHigh,
		TagIDs:   []string{tag.ID},
	})
	if err != nil {
		t.Fatalf("TaskService.Create failed: %v", err)
	}
	sub, err := h.bundle.Tasks.CreateSubtask(ctx, task.ID, "Write tests")
	if err != nil {
		t.Fatalf("CreateSubtask failed: %v", err)
	}
	if sub, err = h.bundle.Tasks.UpdateSubtaskTitle(ctx, sub.ID, "Write integration tests"); err != nil || sub.Title != "Write integration tests" {
		t.Fatalf("UpdateSubtaskTitle = (%+v, %v)", sub, err)
	}
	if sub, err = h.bundle.Tasks.ToggleSubtask(ctx, sub.ID); err != nil || !sub.Done {
		t.Fatalf("ToggleSubtask = (%+v, %v)", sub, err)
	}

	detail, err := h.bundle.Tasks.GetDetail(ctx, task.ID)
	if err != nil || len(detail.Subtasks) != 1 || !detail.Subtasks[0].Done || len(detail.TagIDs) != 1 {
		t.Fatalf("unexpected GetDetail: (%+v, %v)", detail, err)
	}
}

func TestServiceQuickAddQueryAndHaptics(t *testing.T) {
	h := newServiceHarness(t)
	ctx := context.Background()

	list, err := h.bundle.Lists.Create(ctx, store.ListInput{Name: "Work", Color: "#ef4444"})
	if err != nil {
		t.Fatalf("ListService.Create failed: %v", err)
	}
	tag, err := h.bundle.Tags.Create(ctx, store.TagInput{Name: "DeepWork"})
	if err != nil {
		t.Fatalf("TagService.Create failed: %v", err)
	}
	due := domain.EndOfDayMs(time.Now().UnixMilli(), "UTC", 0)
	created, err := h.bundle.Tasks.QuickAddInContext(ctx, QuickAddContextInput{
		RawText:          "Review PR #Urgent #urgent",
		Timezone:         "UTC",
		DefaultListID:    &list.ID,
		DefaultPriority:  domain.PriorityMedium,
		DefaultDueAtMs:   &due,
		DefaultDueAllDay: true,
		DefaultTagIDs:    []string{tag.ID},
	})
	if err != nil || created.Title != "Review PR" || created.Priority != domain.PriorityMedium || created.ListID == nil || *created.ListID != list.ID {
		t.Fatalf("QuickAddInContext = (%+v, %v)", created, err)
	}
	detail, err := h.bundle.Tasks.GetDetail(ctx, created.ID)
	if err != nil || len(detail.TagIDs) != 2 {
		t.Fatalf("expected 2 merged tags, got (%+v, %v)", detail.TagIDs, err)
	}
	if queried, err := h.bundle.Tasks.Query(ctx, store.TaskFilter{View: domain.ViewList, ListID: list.ID, Timezone: "UTC"}); err != nil || len(queried) != 1 {
		t.Fatalf("Query(ViewList) = (%d items, %v), want 1", len(queried), err)
	}
	newTitle := "Review PR v2"
	if _, err := h.bundle.Tasks.Update(ctx, created.ID, store.TaskUpdateInput{Title: &newTitle}); err != nil {
		t.Fatalf("TaskService.Update failed: %v", err)
	}
	if res, err := h.bundle.Tasks.ToggleComplete(ctx, created.ID, "UTC"); err != nil || res.Task.Status != domain.StatusDone {
		t.Fatalf("ToggleComplete(done) = (%+v, %v)", res, err)
	}
	if res, err := h.bundle.Tasks.ToggleComplete(ctx, created.ID, "UTC"); err != nil || res.Task.Status != domain.StatusTodo {
		t.Fatalf("ToggleComplete(todo) = (%+v, %v)", res, err)
	}

	h.bundle.Tasks.HideQuickAdd()
	h.shell.mu.Lock()
	gotSuccess, gotSelection, gotHide := h.shell.hapticSuccess, h.shell.hapticSelection, h.shell.hideQuickAdd
	h.shell.mu.Unlock()
	if gotSuccess < 2 || gotSelection < 1 || gotHide != 1 {
		t.Fatalf("expected haptics/hide recorded (>=2,>=1,1), got (%d,%d,%d)", gotSuccess, gotSelection, gotHide)
	}

	if counts, err := h.bundle.Tasks.SidebarCounts(ctx, time.Now().UnixMilli(), "UTC"); err != nil || counts.All != 1 || counts.ByList[list.ID] != 1 {
		t.Fatalf("unexpected SidebarCounts: (%+v, %v)", counts, err)
	}
	if err := h.bundle.Tasks.Delete(ctx, created.ID); err != nil {
		t.Fatalf("TaskService.Delete failed: %v", err)
	}
}

func TestServicePomodoroTaskResolution(t *testing.T) {
	h := newServiceHarness(t)
	ctx := context.Background()

	task, err := h.bundle.Tasks.Create(ctx, store.TaskCreateInput{Title: "Ship UX polish", Priority: domain.PriorityHigh})
	if err != nil {
		t.Fatalf("TaskService.Create failed: %v", err)
	}
	snap := h.bundle.Pomodoro.StartFocus(ctx, task.ID, 15)
	if snap.State != pomodoro.StateRunning || snap.TaskID != task.ID || snap.TaskTitle != "Ship UX polish" {
		t.Fatalf("StartFocus valid task = %+v", snap)
	}
	if paused := h.bundle.Pomodoro.Pause(); paused.State != pomodoro.StatePaused {
		t.Fatalf("Pause = %+v", paused)
	}
	if resumed := h.bundle.Pomodoro.Resume(); resumed.State != pomodoro.StateRunning {
		t.Fatalf("Resume = %+v", resumed)
	}
	if stopped := h.bundle.Pomodoro.Stop(); stopped.State != pomodoro.StateIdle {
		t.Fatalf("Stop = %+v", stopped)
	}
	if brk := h.bundle.Pomodoro.StartBreak(false); brk.Phase != pomodoro.PhaseShortBreak || brk.State != pomodoro.StateRunning {
		t.Fatalf("StartBreak = %+v", brk)
	}
	h.bundle.Pomodoro.Stop()

	invalidSnap := h.bundle.Pomodoro.StartFocus(ctx, "non-existent-task-id", 25)
	if invalidSnap.TaskID != "" || invalidSnap.TaskTitle != "" {
		t.Fatalf("expected invalid taskID to clear before focus start, got %+v", invalidSnap)
	}
	h.bundle.Pomodoro.Stop()

	if stats, err := h.bundle.Pomodoro.Stats(ctx, time.Now().UnixMilli(), "UTC"); err != nil || stats.TotalCount != 0 {
		t.Fatalf("Pomodoro.Stats = (%+v, %v)", stats, err)
	}
}

func TestServiceAppInfoHealthAndSync(t *testing.T) {
	h := newServiceHarness(t)
	ctx := context.Background()

	if _, err := h.bundle.Lists.Create(ctx, store.ListInput{Name: "Work", Color: "#6366f1"}); err != nil {
		t.Fatalf("ListService.Create failed: %v", err)
	}
	if _, err := h.bundle.Tasks.Create(ctx, store.TaskCreateInput{Title: "Sync me"}); err != nil {
		t.Fatalf("TaskService.Create failed: %v", err)
	}

	info, err := h.bundle.App.Info(ctx)
	if err != nil || info.Stats.ListsCount != 1 || info.Stats.TasksCount != 1 {
		t.Fatalf("App.Info = (%+v, %v)", info, err)
	}
	health, err := h.bundle.App.CheckServerHealth(ctx, h.serverURL)
	if err != nil || health.Status != "ok" || health.DB != "ok" {
		t.Fatalf("CheckServerHealth = (%+v, %v)", health, err)
	}
	if _, err := h.bundle.App.CheckServerHealth(ctx, "ftp://example.com"); err == nil || !strings.Contains(err.Error(), "valid http(s) URL") {
		t.Fatalf("expected invalid scheme error, got %v", err)
	}

	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"degraded"}`))
	}))
	defer badSrv.Close()
	if _, err := h.bundle.App.CheckServerHealth(ctx, badSrv.URL); err == nil || !strings.Contains(err.Error(), "unhealthy") {
		t.Fatalf("expected unhealthy status error, got %v", err)
	}

	if initial := h.bundle.Sync.Status(ctx); initial.LoggedIn || initial.State != syncer.StateLocalOnly {
		t.Fatalf("unexpected initial Sync.Status: %+v", initial)
	}
	if regSt, err := h.bundle.Sync.Register(ctx, h.serverURL, "alice@example.com", "strongpass123"); err != nil || !regSt.LoggedIn || regSt.UserEmail != "alice@example.com" {
		t.Fatalf("Sync.Register = (%+v, %v)", regSt, err)
	}
	if syncSt, err := h.bundle.Sync.SyncNow(ctx); err != nil || syncSt.PendingCount != 0 {
		t.Fatalf("Sync.SyncNow = (%+v, %v)", syncSt, err)
	}
	if outSt := h.bundle.Sync.Logout(ctx); outSt.LoggedIn || outSt.State != syncer.StateLocalOnly {
		t.Fatalf("Sync.Logout = %+v", outSt)
	}

	// App.ExportData & App.ImportData round-trip and idempotent skip.
	exported, err := h.bundle.App.ExportData(ctx)
	if err != nil || exported.ListsCount != 1 || exported.TasksCount != 1 {
		t.Fatalf("App.ExportData = (%+v, %v)", exported, err)
	}
	skipped, err := h.bundle.App.ImportData(ctx, exported.JSON, store.ImportConflictSkip)
	if err != nil || skipped.TotalImported() != 0 || skipped.TasksSkipped != 1 {
		t.Fatalf("App.ImportData skip = (%+v, %v)", skipped, err)
	}
	if _, err := h.bundle.App.ImportData(ctx, "{invalid", store.ImportConflictSkip); err == nil {
		t.Fatal("expected App.ImportData to reject invalid JSON")
	}
}

func TestAIServiceUndoBatchOutcomeConflictAndNoSpuriousSync(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	sec := secrets.NewMemorySecrets()
	aiEng := ai.NewEngine(st, sec, nil)
	mutateCalls := 0
	svc := NewAIService(aiEng, func() { mutateCalls++ })

	// SaveConfig must NOT leak key and must NOT fire onMutate cloud sync.
	cfg, err := svc.SaveConfig(ctx, ai.SaveConfigInput{
		Enabled: true,
		Preset:  ai.PresetOpenAI,
		BaseURL: "https://api.openai.com/v1",
		Model:   "gpt-4o-mini",
		APIKey:  "sk-service-secret",
	})
	if err != nil || !cfg.HasApiKey || mutateCalls != 0 {
		t.Fatalf("SaveConfig = (%+v, %v), mutateCalls=%d (want 0)", cfg, err, mutateCalls)
	}

	// ApplyProposal commits and triggers onMutate once.
	taskTitle := "AI Created"
	res, err := svc.ApplyProposal(ctx, store.ActionBatchInput{
		Summary: "Create one task",
		Ops:     []store.ActionOp{{Op: store.OpCreateTask, Title: &taskTitle}},
	})
	if err != nil || res.BatchID == "" || mutateCalls != 1 {
		t.Fatalf("ApplyProposal = (%+v, %v), mutateCalls=%d (want 1)", res, err, mutateCalls)
	}
	taskID := res.Effects[0].TargetID

	// Modify task out-of-band to trigger undo conflict protection.
	edited := "Edited by user"
	if _, err := st.UpdateTask(ctx, taskID, store.TaskUpdateInput{Title: &edited}); err != nil {
		t.Fatal(err)
	}

	// Non-forced UndoBatch MUST return Undone=false with Conflict, err=nil, and NOT increment mutateCalls!
	outcome, err := svc.UndoBatch(ctx, res.BatchID, false)
	if err != nil || outcome.Undone || outcome.Conflict == nil || mutateCalls != 1 {
		t.Fatalf("conflicted UndoBatch = (%+v, %v), mutateCalls=%d (want 1)", outcome, err, mutateCalls)
	}

	// Forced UndoBatch MUST succeed and trigger onMutate (count -> 2).
	forced, err := svc.UndoBatch(ctx, res.BatchID, true)
	if err != nil || !forced.Undone || forced.Result == nil || mutateCalls != 2 {
		t.Fatalf("forced UndoBatch = (%+v, %v), mutateCalls=%d (want 2)", forced, err, mutateCalls)
	}
}

func TestServiceSetAppVersionPropagatesToInfoAndExport(t *testing.T) {
	h := newServiceHarness(t)
	ctx := context.Background()

	SetAppVersion(h.bundle, " 0.2.0-rc.1 ")
	info, err := h.bundle.App.Info(ctx)
	if err != nil || info.Version != "0.2.0-rc.1" {
		t.Fatalf("App.Info after SetAppVersion = (%+v, %v), want Version=0.2.0-rc.1", info, err)
	}

	exported, err := h.bundle.App.ExportData(ctx)
	if err != nil || !strings.Contains(exported.JSON, `"appVersion": "0.2.0-rc.1"`) {
		t.Fatalf("ExportData did not include updated appVersion: err=%v json=%s", err, exported.JSON)
	}

	// Empty or whitespace version must leave existing version untouched.
	SetAppVersion(h.bundle, "   ")
	infoAfterBlank, err := h.bundle.App.Info(ctx)
	if err != nil || infoAfterBlank.Version != "0.2.0-rc.1" {
		t.Fatalf("blank SetAppVersion overwrote version: (%+v, %v)", infoAfterBlank, err)
	}
}
