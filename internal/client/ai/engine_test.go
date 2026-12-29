package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
)

type memSecrets struct {
	mu       sync.Mutex
	vals     map[string]string
	getCalls int
	getErr   error
	setErr   error
	onSet    func()
}

func newMemSecrets() *memSecrets {
	return &memSecrets{vals: map[string]string{}}
}

func (m *memSecrets) Get(key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.getCalls++
	if m.getErr != nil {
		return "", m.getErr
	}
	return m.vals[key], nil
}

func (m *memSecrets) Set(key, value string) error {
	m.mu.Lock()
	if m.setErr != nil {
		m.mu.Unlock()
		return m.setErr
	}
	m.vals[key] = value
	cb := m.onSet
	m.mu.Unlock()
	if cb != nil {
		cb()
	}
	return nil
}

func (m *memSecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.vals, key)
	return nil
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("store.Open failed: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func mockOpenAIServer(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(handler))
	t.Cleanup(srv.Close)
	return srv
}

func writeChatJSON(w http.ResponseWriter, content string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":      "chatcmpl-test",
		"object":  "chat.completion",
		"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": content}, "finish_reason": "stop"}},
	})
}

func writeChatSSE(w http.ResponseWriter, content string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	chunk, _ := json.Marshal(map[string]any{
		"id":     "chatcmpl-sse",
		"object": "chat.completion.chunk",
		"choices": []map[string]any{{
			"index": 0,
			"delta": map[string]any{"role": "assistant", "content": content},
		}},
	})
	doneChunk, _ := json.Marshal(map[string]any{
		"id":      "chatcmpl-sse",
		"object":  "chat.completion.chunk",
		"choices": []map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
	})
	_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\ndata: [DONE]\n\n", chunk, doneChunk)
}

func TestAIConfigIsolationWriteOrderAndRedaction(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	var openaiHits atomic.Int32
	var lastAuth atomic.Value
	openaiSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		openaiHits.Add(1)
		lastAuth.Store(r.Header.Get("Authorization"))
		writeChatJSON(w, `{"ok":true}`)
	})

	var otherHostAuth atomic.Value
	otherSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		otherHostAuth.Store(r.Header.Get("Authorization"))
		writeChatJSON(w, `{"ok":true}`)
	})

	eng := NewEngine(st, sec, nil)

	// 1. Default disabled: zero outbound calls.
	cfg, err := eng.GetConfig(ctx)
	if err != nil || cfg.Enabled || cfg.HasApiKey {
		t.Fatalf("unexpected default config: (%+v, %v)", cfg, err)
	}
	if _, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "Buy milk"}); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("expected ErrAIDisabled when disabled, got %v", err)
	}
	if openaiHits.Load() != 0 {
		t.Fatalf("expected 0 HTTP hits while disabled")
	}

	// 2. Save OpenAI preset with secret key -> zero key in sync_meta, zero key in ConfigView JSON.
	secretKey := "sk-prod-super-secret-123456"
	saved, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOpenAI,
		BaseURL: openaiSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
		APIKey:  secretKey,
	})
	if err != nil || !saved.Enabled || !saved.HasApiKey {
		t.Fatalf("SaveConfig openai failed: (%+v, %v)", saved, err)
	}
	metaRaw, err := st.GetMeta(ctx, "ai_config_json")
	if err != nil || strings.Contains(metaRaw, secretKey) {
		t.Fatalf("API key leaked into sync_meta: %q (err=%v)", metaRaw, err)
	}
	viewJSON, _ := json.Marshal(saved)
	if strings.Contains(string(viewJSON), secretKey) {
		t.Fatalf("API key leaked into ConfigView JSON: %s", string(viewJSON))
	}

	// 3. TestConnection to a DIFFERENT origin without supplying a new key MUST NOT leak saved OpenAI key!
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOpenAI,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("TestConnection otherSrv failed: %v", err)
	}
	if got, _ := otherHostAuth.Load().(string); got != "" {
		t.Fatalf("cross-origin TestConnection leaked Authorization header %q", got)
	}

	// 3b. Changing origin on the SAME openai preset without supplying a new key MUST detach & clear stale key.
	rebound, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOpenAI,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
	})
	if err != nil || rebound.HasApiKey {
		t.Fatalf("expected HasApiKey=false after changing origin without new key, got (%+v, %v)", rebound, err)
	}
	otherHostAuth.Store("")
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOpenAI,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("TestConnection after origin change failed: %v", err)
	}
	if got, _ := otherHostAuth.Load().(string); got != "" {
		t.Fatalf("origin-changed openai preset leaked stale Authorization header %q", got)
	}

	// 4. Switch to Ollama preset without key -> MUST NOT inherit OpenAI key!
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "qwen2.5:7b",
	}); err != nil {
		t.Fatalf("SaveConfig ollama failed: %v", err)
	}
	otherHostAuth.Store("")
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOllama,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "qwen2.5:7b",
	}); err != nil {
		t.Fatalf("TestConnection ollama failed: %v", err)
	}
	if got, _ := otherHostAuth.Load().(string); got != "" {
		t.Fatalf("ollama preset leaked cloud Authorization header %q", got)
	}

	// 5. Keychain Set failure MUST NOT mutate sync_meta.
	beforeMeta, _ := st.GetMeta(ctx, "ai_config_json")
	sec.setErr = errors.New("keychain locked")
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetDeepSeek,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "deepseek-chat",
		APIKey:  "sk-fail-write",
	}); err == nil {
		t.Fatal("expected SaveConfig error when Keychain Set fails")
	}
	sec.setErr = nil
	afterMeta, _ := st.GetMeta(ctx, "ai_config_json")
	if afterMeta != beforeMeta {
		t.Fatalf("sync_meta mutated despite Keychain Set failure: %s != %s", afterMeta, beforeMeta)
	}

	// 6. Keychain Get ErrUnsupported MUST gracefully degrade GetConfig (with KeychainWarning) when a saved key exists.
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOpenAI,
		BaseURL: otherSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
		APIKey:  secretKey,
	}); err != nil {
		t.Fatalf("SaveConfig openai before Keychain degradation check failed: %v", err)
	}
	sec.getErr = errors.ErrUnsupported
	degraded, err := eng.GetConfig(ctx)
	if err != nil || degraded.HasApiKey || degraded.KeychainWarning == "" {
		t.Fatalf("expected graceful degradation on ErrUnsupported, got (%+v, %v)", degraded, err)
	}
	sec.getErr = nil

	// 7. Upstream 401 echoing API key back in body MUST be redacted in returned error.
	echoSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprintf(w, `{"error":"invalid api key %s"}`, secretKey)
	})
	_, err = eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOpenAI,
		BaseURL: echoSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
		APIKey:  secretKey,
	})
	if err == nil {
		t.Fatal("expected 401 error from echoSrv")
	}
	if strings.Contains(err.Error(), secretKey) || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected echoed API key redacted in error, got %q", err.Error())
	}
}

func TestAIClientRejectsRedirectsBadURLsAndOversizedBodies(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	// Invalid URLs: scheme, embedded credentials, query, fragment.
	for _, bad := range []string{
		"",
		"file:///etc/passwd",
		"ftp://example.com/v1",
		"https://user:pass@api.openai.com/v1",
		"https://api.openai.com/v1?api_key=leak",
		"https://api.openai.com/v1#frag",
		"https:///missing-host",
	} {
		if _, _, err := ValidateBaseURL(bad); err == nil {
			t.Errorf("ValidateBaseURL(%q) succeeded, want error", bad)
		}
	}

	// Redirect probe MUST receive 0 hits (never follow redirect carrying Authorization).
	var probeHits atomic.Int32
	probeSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		probeHits.Add(1)
		writeChatJSON(w, `{"ok":true}`)
	})
	redirSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, probeSrv.URL+"/v1/chat/completions", http.StatusFound)
	})

	eng := NewEngine(st, sec, nil)
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOpenAI,
		BaseURL: redirSrv.URL + "/v1",
		Model:   "gpt-4o-mini",
		APIKey:  "sk-never-redirect",
	}); err == nil {
		t.Fatal("expected redirect rejection error")
	}
	if probeHits.Load() != 0 {
		t.Fatalf("redirect target received %d hits, want 0", probeHits.Load())
	}

	// Oversized (>2 MiB) response body must fail cleanly.
	hugeSrv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"` + strings.Repeat("a", MaxResponseBytes+1024) + `"}}]}`))
	})
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetOllama,
		BaseURL: hugeSrv.URL + "/v1",
		Model:   "qwen2.5:7b",
	}); err == nil {
		t.Fatal("expected oversized response error")
	}

	// Balanced-brace extraction strips <think>{bad}</think> and markdown fences.
	extracted, err := extractJSONObject("<think>consider {broken: json} first</think>\n```json\n{\"summary\":\"ok\",\"ops\":[]}\n```\nTrailing note.")
	if err != nil || extracted != `{"summary":"ok","ops":[]}` {
		t.Fatalf("extractJSONObject failed: (%q, %v)", extracted, err)
	}
}

func TestAIEnginePreviewIsolationFieldDiffAndDeleteBlock(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	existing, err := st.CreateTask(ctx, "Quarterly report")
	if err != nil {
		t.Fatal(err)
	}

	var nextReply atomic.Value
	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeChatSSE(w, nextReply.Load().(string))
	})
	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: srv.URL + "/v1",
		Model:   "qwen2.5:7b",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Capture preview: returns field-level ProposalItemView + highImpactWarnings, ZERO DB writes.
	statsBefore, _ := st.Stats(ctx)
	nextReply.Store(fmt.Sprintf(`{
		"assistantMessage": "Extracted 2 changes",
		"summary": "Capture meeting notes",
		"ops": [
			{"op":"create_task","title":"Book venue","dueDate":"2026-12-29","priority":3,"tagNames":["Event"],"subtasks":["Compare prices","Sign contract"]},
			{"op":"update_task","taskId":"%s","status":"wont_do","clearDue":true,"notes":"Replaced by Q1 plan"}
		]
	}`, existing.ID))
	prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "Book venue and drop quarterly report", Timezone: "UTC"})
	if err != nil {
		t.Fatalf("ProposeCapture failed: %v", err)
	}
	if len(prop.Items) != 2 {
		t.Fatalf("expected 2 field-level ProposalItemViews, got %+v", prop.Items)
	}
	joined0 := strings.Join(prop.Items[0].Details, " ")
	if !strings.Contains(joined0, "Compare prices") || !strings.Contains(joined0, "2026-12-29") {
		t.Fatalf("expected create_task item details to show subtasks and dueDate, got %+v", prop.Items[0])
	}
	joinedWarnings := strings.Join(prop.Items[1].HighImpactWarnings, " | ")
	for _, wantWarn := range []string{"不做了", "清空现有截止日期", "覆盖任务现有备注"} {
		if !strings.Contains(joinedWarnings, wantWarn) {
			t.Fatalf("expected highImpactWarnings to contain %q, got %+v", wantWarn, prop.Items[1].HighImpactWarnings)
		}
	}
	statsAfter, _ := st.Stats(ctx)
	if statsAfter != statsBefore {
		t.Fatalf("ProposeCapture mutated DB before user confirm: before=%+v after=%+v", statsBefore, statsAfter)
	}

	// 2. Delete op from LLM MUST be blocked with ErrUnsupportedActionOp.
	nextReply.Store(fmt.Sprintf(`{"assistantMessage":"ok","summary":"delete","ops":[{"op":"delete_task","taskId":"%s"}]}`, existing.ID))
	if _, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "delete it", Timezone: "UTC"}); !errors.Is(err, store.ErrUnsupportedActionOp) {
		t.Fatalf("expected ErrUnsupportedActionOp for LLM delete_task, got %v", err)
	}

	// 3. Breakdown returns subtasks field diff + clamped Pomodoro advice.
	nextReply.Store(fmt.Sprintf(`{
		"assistantMessage": "Split into 2 steps",
		"summary": "Break down quarterly report",
		"recommendedFocusMinutes": 180,
		"estimatedPomodoros": 3,
		"focusTip": "Start with outline",
		"ops": [{"op":"add_subtasks","taskId":"%s","titles":["Gather KPIs","Write summary"]}]
	}`, existing.ID))
	bd, err := eng.ProposeBreakdown(ctx, BreakdownRequest{TaskID: existing.ID, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("ProposeBreakdown failed: %v", err)
	}
	if bd.BreakdownAdvice == nil || bd.BreakdownAdvice.RecommendedFocusMinutes != 120 || bd.BreakdownAdvice.EstimatedPomodoros != 3 {
		t.Fatalf("expected clamped BreakdownAdvice (120 min, 3 pomodoros), got %+v", bd.BreakdownAdvice)
	}
	if !strings.Contains(strings.Join(bd.Items[0].Details, " "), "Gather KPIs") {
		t.Fatalf("expected subtask titles in Breakdown ProposalItemView, got %+v", bd.Items[0])
	}

	// 4. GenerateReview keeps narrative report even if suggestedOps contains a forbidden delete op.
	nextReply.Store(`{
		"headline": "Steady week",
		"highlights": ["Completed key milestones"],
		"procrastinationNotes": ["Unscheduled inbox backlog"],
		"nextActions": ["Schedule top 3 tasks"],
		"suggestedSummary": "Bad suggestion",
		"suggestedOps": [{"op":"delete_task","taskId":"bad"}]
	}`)
	rev, err := eng.GenerateReview(ctx, ReviewRequest{Days: 7, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("GenerateReview failed: %v", err)
	}
	if rev.Headline != "Steady week" || rev.SuggestedProposal != nil || rev.SuggestedProposalNote == "" {
		t.Fatalf("expected degraded review with nil SuggestedProposal and note, got %+v", rev)
	}
}

func TestAIEngineApplyAndUndoBatchOutcomeConflict(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()
	eng := NewEngine(st, sec, nil)

	existing, err := st.CreateTask(ctx, "Initial title")
	if err != nil {
		t.Fatal(err)
	}
	newTitle := "AI updated title"
	res, err := eng.ApplyProposal(ctx, store.ActionBatchInput{
		Summary: "Apply AI edit",
		Ops:     []store.ActionOp{{Op: store.OpUpdateTask, TaskID: existing.ID, Title: &newTitle}},
	})
	if err != nil || res.BatchID == "" {
		t.Fatalf("ApplyProposal failed: (%+v, %v)", res, err)
	}
	batches, err := eng.ListRecentBatches(ctx, 5)
	if err != nil || len(batches) != 1 || batches[0].Source != "ai" {
		t.Fatalf("expected 1 recent ai batch, got (%+v, %v)", batches, err)
	}

	// Simulate post-batch manual edit -> non-forced UndoBatch MUST return structured Conflict without error!
	manualTitle := "Manual user edit"
	if _, err := st.UpdateTask(ctx, existing.ID, store.TaskUpdateInput{Title: &manualTitle}); err != nil {
		t.Fatal(err)
	}
	outcome, err := eng.UndoBatch(ctx, res.BatchID, false)
	if err != nil || outcome.Undone || outcome.Conflict == nil || len(outcome.Conflict.Conflicts) == 0 {
		t.Fatalf("expected structured UndoBatchOutcome conflict, got (%+v, %v)", outcome, err)
	}

	// Explicit force=true MUST succeed and revert title in SQLite.
	forced, err := eng.UndoBatch(ctx, res.BatchID, true)
	if err != nil || !forced.Undone || forced.Result == nil {
		t.Fatalf("expected forced undo success, got (%+v, %v)", forced, err)
	}
	reverted, err := st.GetTaskDetail(ctx, existing.ID)
	if err != nil || reverted.Title != "Initial title" {
		t.Fatalf("expected forced undo to restore title to %q, got (%+v, %v)", "Initial title", reverted, err)
	}
}

func TestAIEngineScheduleReviewAndClearAPIKey(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	existing, err := st.CreateTask(ctx, "清理技术债")
	if err != nil {
		t.Fatal(err)
	}

	var nextReply atomic.Value
	var lastAuth atomic.Value
	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastAuth.Store(r.Header.Get("Authorization"))
		bodyBytes, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(bodyBytes), `"stream":true`) {
			writeChatJSON(w, "ok")
			return
		}
		writeChatSSE(w, nextReply.Load().(string))
	})

	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetDeepSeek,
		BaseURL: srv.URL + "/v1",
		Model:   "deepseek-flash",
		APIKey:  "sk-clear-me-123",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. ProposeSchedule happy path & oversized goal guard
	nextReply.Store(fmt.Sprintf(`{
		"assistantMessage": "安排到明天处理",
		"summary": "AI 智能排期",
		"ops": [{"op":"update_task","taskId":"%s","dueDate":"2026-12-29"}]
	}`, existing.ID))
	sched, err := eng.ProposeSchedule(ctx, ScheduleRequest{HorizonDays: 7, Timezone: "UTC", Goal: "优先处理技术债"})
	if err != nil || sched.Kind != "schedule" || len(sched.Items) != 1 {
		t.Fatalf("unexpected ProposeSchedule result: (%+v, %v)", sched, err)
	}
	if _, err := eng.ProposeSchedule(ctx, ScheduleRequest{Goal: strings.Repeat("x", maxExtraInputBytes+1)}); !errors.Is(err, ErrInvalidAIInput) {
		t.Fatalf("expected ErrInvalidAIInput for oversized goal, got %v", err)
	}

	// 2. GenerateReview with valid SuggestedProposal (0 DB writes before confirm)
	statsBefore, _ := st.Stats(ctx)
	nextReply.Store(`{
		"headline": "节奏良好",
		"highlights": ["完成主线任务"],
		"procrastinationNotes": ["积压 1 项待办"],
		"nextActions": ["明天处理技术债"],
		"suggestedSummary": "复盘跟进",
		"suggestedOps": [{"op":"create_task","title":"复盘行动项","priority":2}]
	}`)
	rev, err := eng.GenerateReview(ctx, ReviewRequest{Days: 7, Timezone: "UTC"})
	if err != nil || rev.SuggestedProposal == nil || len(rev.SuggestedProposal.Items) != 1 || rev.SuggestedProposalNote != "" {
		t.Fatalf("expected valid review with SuggestedProposal, got (%+v, %v)", rev, err)
	}
	statsAfter, _ := st.Stats(ctx)
	if statsAfter != statsBefore {
		t.Fatalf("GenerateReview mutated DB before confirm: before=%+v after=%+v", statsBefore, statsAfter)
	}

	// 3. SaveConfig(ClearAPIKey: true) removes Keychain secret and stops sending Authorization
	cleared, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled:     true,
		Preset:      PresetDeepSeek,
		BaseURL:     srv.URL + "/v1",
		Model:       "deepseek-flash",
		ClearAPIKey: true,
	})
	if err != nil || cleared.HasApiKey {
		t.Fatalf("expected HasApiKey=false after ClearAPIKey, got (%+v, %v)", cleared, err)
	}
	if stored, _ := sec.Get(secretKeyPrefix + string(PresetDeepSeek)); stored != "" {
		t.Fatalf("expected Keychain secret deleted after ClearAPIKey, got %q", stored)
	}
	lastAuth.Store("sentinel")
	if _, err := eng.TestConnection(ctx, ConnectionTestInput{
		Preset:  PresetDeepSeek,
		BaseURL: srv.URL + "/v1",
		Model:   "deepseek-flash",
	}); err != nil {
		t.Fatalf("TestConnection after ClearAPIKey failed: %v", err)
	}
	if lastAuth.Load() != "" {
		t.Fatalf("expected zero Authorization header after ClearAPIKey, got %q", lastAuth.Load())
	}
}

func TestDiffViewCoversAllMutableActionOpFields(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	workList, err := st.CreateList(ctx, store.ListInput{Name: "工作", Color: "#1f5fe0"})
	if err != nil {
		t.Fatal(err)
	}
	urgentTag, err := st.CreateTag(ctx, store.TagInput{Name: "紧急"})
	if err != nil {
		t.Fatal(err)
	}
	existing, err := st.CreateTask(ctx, "每周复盘")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTask(ctx, existing.ID, store.TaskUpdateInput{ListID: &workList.ID}); err != nil {
		t.Fatal(err)
	}
	sub, err := st.CreateSubtask(ctx, existing.ID, "整理本周指标")
	if err != nil {
		t.Fatal(err)
	}
	recurRule := `{"freq":"weekly","interval":1}`
	dueMs := int64(1700000000000)
	recurTask, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:          "周例会准备",
		DueAtMs:        &dueMs,
		DueAllDay:      true,
		RecurrenceRule: recurRule,
	})
	if err != nil {
		t.Fatal(err)
	}

	reply := fmt.Sprintf(`{
		"assistantMessage": "Update all fields",
		"summary": "Full field audit",
		"ops": [
			{"op":"create_list","name":"新项目","color":"#0f8a5f","ref":"new_list"},
			{"op":"update_task","taskId":"%s","listId":"","dueAtMs":1700000000000,"dueAllDay":false,"recurrenceRule":"","clearTags":true,"notes":"   "},
			{"op":"create_task","title":"周期巡检","listId":"@new_list","dueAtMs":1700000000000,"dueAllDay":true,"recurrenceRule":"{\"freq\":\"weekly\",\"interval\":1}","tagIds":["%s"]},
			{"op":"quick_add","rawText":"提交周报 !高 #紧急","listId":"%s","ref":"qa_task"},
			{"op":"add_subtasks","taskId":"@qa_task","titles":["核对数据"]},
			{"op":"complete_task","taskId":"%s","done":true},
			{"op":"set_subtask_done","subtaskId":"%s","done":true}
		]
	}`, existing.ID, urgentTag.ID, workList.ID, recurTask.ID, sub.ID)

	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeChatSSE(w, reply)
	})
	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: srv.URL + "/v1",
		Model:   "qwen3:8b",
	}); err != nil {
		t.Fatal(err)
	}

	prop, err := eng.ProposeCapture(ctx, CaptureRequest{RawText: "audit all 7 ops", Timezone: "UTC"})
	if err != nil {
		t.Fatalf("ProposeCapture failed: %v", err)
	}
	if len(prop.Items) != 7 {
		t.Fatalf("expected 7 preview items covering all allowed ops, got %+v", prop.Items)
	}

	// 0: create_list
	if prop.Items[0].Badge != "新建清单" || prop.Items[0].TargetTitle != "新项目" {
		t.Fatalf("unexpected create_list item: %+v", prop.Items[0])
	}

	// 1: update_task with ClearList, due, ClearRecurrence, ClearTags, empty Notes
	updDetails := strings.Join(prop.Items[1].Details, " | ")
	updWarnings := strings.Join(prop.Items[1].HighImpactWarnings, " | ")
	for _, want := range []string{"移回收集箱", "2023-11-14", "清空重复规则", "清空全部标签", "清空备注"} {
		if !strings.Contains(updDetails, want) {
			t.Fatalf("update_task preview missing %q in details: %s", want, updDetails)
		}
	}
	for _, wantWarn := range []string{"移回收集箱", "清空任务现有重复规则", "清空任务现有全部标签", "清空任务现有备注"} {
		if !strings.Contains(updWarnings, wantWarn) {
			t.Fatalf("update_task preview missing high-impact warning %q: %s", wantWarn, updWarnings)
		}
	}

	// 2: create_task resolving @new_list and formatting weekly recurrence in Chinese
	createDetails := strings.Join(prop.Items[2].Details, " | ")
	for _, want := range []string{"新项目", "2023-11-14", "全天", "每周", "#紧急"} {
		if !strings.Contains(createDetails, want) {
			t.Fatalf("create_task preview missing %q in details: %s", want, createDetails)
		}
	}

	// 3 & 4: quick_add localized Chinese details + @qa_task ref resolution in downstream add_subtasks
	quickDetails := strings.Join(prop.Items[3].Details, " | ")
	if prop.Items[3].TargetTitle != "提交周报" || strings.Contains(quickDetails, "Quick-add task") || !strings.Contains(quickDetails, "工作") || !strings.Contains(quickDetails, "高 (Q1)") {
		t.Fatalf("unexpected quick_add item: %+v", prop.Items[3])
	}
	if prop.Items[4].TargetTitle != "提交周报" {
		t.Fatalf("expected @qa_task ref to resolve to quick_add title, got %+v", prop.Items[4])
	}

	// 5: complete_task on recurring task notes next occurrence
	compDetails := strings.Join(prop.Items[5].Details, " | ")
	if prop.Items[5].TargetTitle != "周例会准备" || !strings.Contains(compDetails, "标记完成") || !strings.Contains(compDetails, "下一期") {
		t.Fatalf("unexpected complete_task item: %+v", prop.Items[5])
	}

	// 6: set_subtask_done resolves human subtask title instead of raw UUID
	if prop.Items[6].TargetTitle != "整理本周指标" {
		t.Fatalf("expected human subtask title instead of raw UUID, got %+v", prop.Items[6])
	}
}

func TestExtractJSONObjectHandlesUnicodeThinkBlocksWithoutPanic(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "expanding UTF-8 runes U+023A and U+023E inside think",
			raw:  "<THINK>\u023a\u023e reasoning {bad}</THINK>{\"summary\":\"ok\",\"ops\":[]}",
			want: `{"summary":"ok","ops":[]}`,
		},
		{
			name: "shrinking UTF-8 runes U+0130 and U+212A inside think",
			raw:  "<think>İstanbul \u212a {bad}</think>{\"summary\":\"tr\",\"ops\":[]}",
			want: `{"summary":"tr","ops":[]}`,
		},
		{
			name: "unclosed think preceded by expanding rune",
			raw:  "{\"summary\":\"before\",\"ops\":[]}\u023a<think>unclosed tail",
			want: `{"summary":"before","ops":[]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractJSONObject(tc.raw)
			if err != nil {
				t.Fatalf("extractJSONObject failed: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUpstreamErrorRedactsSecretBeforeTruncation(t *testing.T) {
	secret := "sk-boundary-secret-token-9876543210"
	paddedBody := fmt.Sprintf(`{"error":{"message":"%s%s"}}`, strings.Repeat("x", 310), secret)
	got := extractUpstreamError([]byte(paddedBody), secret)
	if strings.Contains(got, "sk-boundary") || strings.Contains(got, secret) {
		t.Fatalf("secret prefix leaked across truncation boundary: %q", got)
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("expected redaction marker before truncation, got: %q", got)
	}
}

func TestSaveConfigCompensatesKeychainWhenSetMetaFails(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()
	eng := NewEngine(st, sec, nil)

	// Save initial origin O1 with K1.
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetCustom,
		BaseURL: "https://o1.example.com/v1",
		Model:   "m1",
		APIKey:  "sk-origin-1",
	}); err != nil {
		t.Fatal(err)
	}

	// Switch to origin O2 with K2: cancel ctx AFTER Keychain.Set succeeds so SetMeta fails mid-save!
	saveCtx, cancel := context.WithCancel(ctx)
	sec.onSet = cancel
	if _, err := eng.SaveConfig(saveCtx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetCustom,
		BaseURL: "https://o2.example.com/v1",
		Model:   "m2",
		APIKey:  "sk-origin-2",
	}); err == nil {
		t.Fatal("expected SaveConfig to fail when SetMeta fails on cancelled context")
	}
	sec.onSet = nil

	// Ensure K2 was deleted by compensation and NOT left bound to stale origin O1.
	if val, _ := sec.Get(presetSecretKey(PresetCustom)); val != "" {
		t.Fatalf("expected Keychain compensation to clear stale/new key after SetMeta failure, got %q", val)
	}
	view, err := eng.GetConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if view.BaseURL != "https://o1.example.com/v1" || view.HasApiKey {
		t.Fatalf("expected old O1 config with HasApiKey=false after compensation, got %+v", view)
	}
}

func TestDiffViewShowsTimeBlockShiftAndClearWarnings(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	startMs := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC).UnixMilli()
	tbTask, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:       "深度评审会议",
		DueTZ:       "UTC",
		StartAtMs:   &startMs,
		DurationMin: 60,
	})
	if err != nil {
		t.Fatal(err)
	}

	reply := fmt.Sprintf(`{
		"assistantMessage": "Adjusted schedule",
		"summary": "Time block audit",
		"ops": [
			{"op":"update_task","taskId":"%s","dueDate":"2026-12-30"},
			{"op":"update_task","taskId":"%s","dueDate":"2026-12-30 16:00"},
			{"op":"update_task","taskId":"%s","dueDate":"2026-12-30","dueAllDay":true},
			{"op":"update_task","taskId":"%s","clearDue":true}
		]
	}`, tbTask.ID, tbTask.ID, tbTask.ID, tbTask.ID)

	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeChatSSE(w, reply)
	})
	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: srv.URL + "/v1",
		Model:   "qwen3:8b",
	}); err != nil {
		t.Fatal(err)
	}

	prop, err := eng.ProposeSchedule(ctx, ScheduleRequest{HorizonDays: 7, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("ProposeSchedule failed: %v", err)
	}
	if len(prop.Items) != 4 {
		t.Fatalf("expected 4 items, got %d", len(prop.Items))
	}

	// 0: date-only reschedule preserves time block without destructive time-block clear warning.
	d0 := strings.Join(prop.Items[0].Details, " | ")
	w0 := strings.Join(prop.Items[0].HighImpactWarnings, " | ")
	if !strings.Contains(d0, "09:30") || !strings.Contains(d0, "10:30") {
		t.Fatalf("expected date-only diff to state preserved time block 09:30–10:30, got: %s", d0)
	}
	if strings.Contains(w0, "时间块") {
		t.Fatalf("did not expect destructive time-block warning on date-only shift, got: %s", w0)
	}

	// 1, 2, 3: explicit clock time, explicit dueAllDay=true, and clearDue MUST warn that existing time block will be cleared.
	for idx := 1; idx <= 3; idx++ {
		details := strings.Join(prop.Items[idx].Details, " | ")
		warnings := strings.Join(prop.Items[idx].HighImpactWarnings, " | ")
		if !strings.Contains(details, "09:30") || !strings.Contains(warnings, "时间块") {
			t.Fatalf("op[%d] expected time-block clear diff & high-impact warning, details=%q warnings=%q", idx, details, warnings)
		}
	}
}

func TestGetConfigSkipsKeychainReadWithoutSavedKeyOrigin(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()
	eng := NewEngine(st, sec, nil)

	// Fresh default Ollama config has no saved KeyOrigin -> must not poke Keychain.
	view, err := eng.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig default failed: %v", err)
	}
	if view.HasApiKey || sec.getCalls != 0 {
		t.Fatalf("default GetConfig should skip Keychain read: hasApiKey=%v getCalls=%d", view.HasApiKey, sec.getCalls)
	}

	// Saving an OpenAI key binds KeyOrigin -> GetConfig reads Keychain once and reports HasApiKey=true.
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOpenAI,
		BaseURL: "https://api.openai.com/v1",
		Model:   "gpt-4o-mini",
		APIKey:  "sk-lazy-check",
	}); err != nil {
		t.Fatalf("SaveConfig openai failed: %v", err)
	}
	sec.getCalls = 0
	view, err = eng.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig openai failed: %v", err)
	}
	if !view.HasApiKey || sec.getCalls != 1 {
		t.Fatalf("saved-key GetConfig = (hasApiKey=%v, getCalls=%d), want (true, 1)", view.HasApiKey, sec.getCalls)
	}

	// Switching BaseURL to a different origin unmatches KeyOrigin -> GetConfig skips Keychain read.
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOpenAI,
		BaseURL: "https://proxy.example.com/v1",
		Model:   "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("SaveConfig different origin failed: %v", err)
	}
	sec.getCalls = 0
	view, err = eng.GetConfig(ctx)
	if err != nil {
		t.Fatalf("GetConfig mismatched origin failed: %v", err)
	}
	if view.HasApiKey || sec.getCalls != 0 {
		t.Fatalf("mismatched-origin GetConfig should skip Keychain read: hasApiKey=%v getCalls=%d", view.HasApiKey, sec.getCalls)
	}
}

func TestFormatQuickAddItemNilAndExplicitNonePriority(t *testing.T) {
	lookup := &diffLookup{
		listNames:     map[string]string{},
		tagNames:      map[string]string{},
		taskTitles:    map[string]string{},
		subtaskTitles: map[string]string{},
		refNames:      map[string]string{},
		loc:           time.UTC,
		tzName:        "UTC",
	}

	for _, tc := range []struct {
		name      string
		rawText   string
		wantTitle string
	}{
		{name: "omitted_priority_nil", rawText: "买牛奶", wantTitle: "买牛奶"},
		{name: "explicit_none_priority", rawText: "买牛奶 !无", wantTitle: "买牛奶"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := formatQuickAddItem(0, store.ActionOp{Op: store.OpQuickAdd, RawText: tc.rawText}, lookup)
			if item.TargetTitle != tc.wantTitle {
				t.Fatalf("TargetTitle = %q, want %q", item.TargetTitle, tc.wantTitle)
			}
			joined := strings.Join(item.Details, " | ")
			if strings.Contains(joined, "优先级:") {
				t.Fatalf("expected no priority detail line for %q, got %q", tc.rawText, joined)
			}
			if !strings.Contains(joined, "解析自快速输入") {
				t.Fatalf("expected fallback detail for %q, got %q", tc.rawText, joined)
			}
		})
	}
}

func TestDiffViewTimeBlockRemindAppendNotesAndHistoricalCreate(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	startMs := time.Date(2026, 12, 28, 9, 30, 0, 0, time.UTC).UnixMilli()
	tbTask, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:       "架构评审",
		Notes:       "原有设计稿链接",
		DueTZ:       "UTC",
		StartAtMs:   &startMs,
		DurationMin: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	tbTask2, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:       "周报整理",
		DueTZ:       "UTC",
		StartAtMs:   &startMs,
		DurationMin: 60,
	})
	if err != nil {
		t.Fatal(err)
	}

	reply := fmt.Sprintf(`{
		"assistantMessage": "Updated schedule and notes",
		"summary": "Extended ActionOp diff audit",
		"ops": [
			{"op":"create_task","title":"历史导入项","status":"done","completedDate":"2026-12-20","startDate":"2026-12-20 10:00","durationMin":45,"remindDate":"2026-12-20 09:50"},
			{"op":"update_task","taskId":"%s","dueDate":"2026-12-30 16:00","startDate":"2026-12-30 14:00","durationMin":90,"remindDate":"2026-12-30 13:55"},
			{"op":"update_task","taskId":"%s","durationMin":120},
			{"op":"update_task","taskId":"%s","clearTimeBlock":true},
			{"op":"update_task","taskId":"%s","dueDate":"2026-12-30","clearTimeBlock":true,"clearRemind":true},
			{"op":"update_task","taskId":"%s","status":"wont_do","appendNotes":"abandoned: 评审砍掉本期范围"}
		]
	}`, tbTask.ID, tbTask.ID, tbTask.ID, tbTask2.ID, tbTask.ID)

	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeChatSSE(w, reply)
	})
	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: srv.URL + "/v1",
		Model:   "qwen3:8b",
	}); err != nil {
		t.Fatal(err)
	}

	prop, err := eng.ProposeSchedule(ctx, ScheduleRequest{HorizonDays: 7, Timezone: "UTC"})
	if err != nil {
		t.Fatalf("ProposeSchedule failed: %v", err)
	}
	if len(prop.Items) != 6 {
		t.Fatalf("expected 6 preview items, got %d", len(prop.Items))
	}

	// 0: create_task with historical status/completion, time block, and reminder.
	d0 := strings.Join(prop.Items[0].Details, " | ")
	for _, want := range []string{"2026-12-20 10:00", "45 分钟", "2026-12-20 09:50", "已完成", "2026-12-20"} {
		if !strings.Contains(d0, want) {
			t.Fatalf("create_task details missing %q: %s", want, d0)
		}
	}

	// 1: timed dueDate + new time block + reminder must show new time block & reminder with NO clear-time-block warning.
	d1 := strings.Join(prop.Items[1].Details, " | ")
	w1 := strings.Join(prop.Items[1].HighImpactWarnings, " | ")
	for _, want := range []string{"2026-12-30 14:00", "90 分钟", "2026-12-30 13:55"} {
		if !strings.Contains(d1, want) {
			t.Fatalf("update_task[1] details missing %q: %s", want, d1)
		}
	}
	if strings.Contains(w1, "时间块") {
		t.Fatalf("update_task[1] must not emit clear-time-block warning when setting a new time block, got warnings: %s", w1)
	}

	// 2: duration-only update shows duration without clearing time block.
	d2 := strings.Join(prop.Items[2].Details, " | ")
	w2 := strings.Join(prop.Items[2].HighImpactWarnings, " | ")
	if !strings.Contains(d2, "120 分钟") || strings.Contains(w2, "时间块") {
		t.Fatalf("update_task[2] unexpected duration-only diff: details=%q warnings=%q", d2, w2)
	}

	// 3: explicit clearTimeBlock alone reports clearing existing time block with warning.
	d3 := strings.Join(prop.Items[3].Details, " | ")
	w3 := strings.Join(prop.Items[3].HighImpactWarnings, " | ")
	if !strings.Contains(d3, "清空时间块") || !strings.Contains(w3, "时间块") {
		t.Fatalf("update_task[3] expected clear time block diff & warning, details=%q warnings=%q", d3, w3)
	}

	// 4: pure-date dueDate + explicit clearTimeBlock + clearRemind must report clearing (NOT date-only shift).
	d4 := strings.Join(prop.Items[4].Details, " | ")
	w4 := strings.Join(prop.Items[4].HighImpactWarnings, " | ")
	if strings.Contains(d4, "平移") {
		t.Fatalf("update_task[4] must not misreport date-only shift when clearTimeBlock=true: %s", d4)
	}
	for _, want := range []string{"清空时间块", "清空提醒"} {
		if !strings.Contains(d4, want) {
			t.Fatalf("update_task[4] details missing %q: %s", want, d4)
		}
	}
	for _, wantWarn := range []string{"时间块", "提醒"} {
		if !strings.Contains(w4, wantWarn) {
			t.Fatalf("update_task[4] warnings missing %q: %s", wantWarn, w4)
		}
	}

	// 5: appendNotes renders non-overwriting append detail and MUST NOT trigger overwrite-notes warning.
	d5 := strings.Join(prop.Items[5].Details, " | ")
	w5 := strings.Join(prop.Items[5].HighImpactWarnings, " | ")
	if !strings.Contains(d5, "追加备注: abandoned: 评审砍掉本期范围") {
		t.Fatalf("update_task[5] details missing appendNotes entry: %s", d5)
	}
	if !strings.Contains(w5, "不做了") {
		t.Fatalf("update_task[5] expected wont_do warning, got: %s", w5)
	}
	if strings.Contains(w5, "覆盖任务现有备注") {
		t.Fatalf("update_task[5] must not emit overwrite-notes warning for appendNotes, got: %s", w5)
	}
}

func TestAISchemaExposesScheduleAppendNotesAndHidesHistoricalDone(t *testing.T) {
	schema := actionOpItemSchema()
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("actionOpItemSchema missing properties: %+v", schema)
	}
	for _, key := range []string{"appendNotes", "startDate", "durationMin", "clearTimeBlock", "remindDate", "clearRemind"} {
		if _, exists := props[key]; !exists {
			t.Fatalf("actionOpItemSchema missing expected property %q", key)
		}
	}
	for _, forbidden := range []string{"completedDate", "completedAtMs"} {
		if _, exists := props[forbidden]; exists {
			t.Fatalf("actionOpItemSchema must not expose historical completion field %q to embedded LLM", forbidden)
		}
	}
	statusProp, _ := props["status"].(map[string]any)
	statusEnum, _ := statusProp["enum"].([]string)
	if len(statusEnum) != 2 || statusEnum[0] != "todo" || statusEnum[1] != "wont_do" {
		t.Fatalf("status.enum = %v, want [todo wont_do] without done", statusEnum)
	}
	for _, needle := range []string{"appendNotes", "startDate", "durationMin", "clearTimeBlock", "remindDate", "clearRemind"} {
		if !strings.Contains(sharedOpsRules, needle) {
			t.Fatalf("sharedOpsRules missing %q", needle)
		}
	}
}

func TestGenerateReviewForwardsListID(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	sec := newMemSecrets()

	workList, err := st.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	personalList, err := st.CreateList(ctx, store.ListInput{Name: "Personal"})
	if err != nil {
		t.Fatal(err)
	}
	workTask, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{Title: "Work milestone", ListID: &workList.ID})
	if err != nil {
		t.Fatal(err)
	}
	personalTask, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{Title: "Personal errand", ListID: &personalList.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ToggleTaskComplete(ctx, workTask.ID, "UTC"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ToggleTaskComplete(ctx, personalTask.ID, "UTC"); err != nil {
		t.Fatal(err)
	}

	var capturedBody atomic.Value
	srv := mockOpenAIServer(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		capturedBody.Store(string(b))
		writeChatSSE(w, `{"headline":"Work review","highlights":["Shipped work milestone"],"procrastinationNotes":[],"nextActions":[]}`)
	})
	eng := NewEngine(st, sec, nil)
	if _, err := eng.SaveConfig(ctx, SaveConfigInput{
		Enabled: true,
		Preset:  PresetOllama,
		BaseURL: srv.URL + "/v1",
		Model:   "qwen3:8b",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := eng.GenerateReview(ctx, ReviewRequest{Days: 7, Timezone: "UTC", ListID: workList.ID}); err != nil {
		t.Fatalf("GenerateReview(listId) failed: %v", err)
	}
	body, _ := capturedBody.Load().(string)
	if !strings.Contains(body, "Work milestone") || !strings.Contains(body, workList.ID) {
		t.Fatalf("expected review prompt to contain Work milestone and listId %s, got: %s", workList.ID, body)
	}
	if strings.Contains(body, "Personal errand") {
		t.Fatalf("expected review prompt to exclude Personal errand when filtered by listId, got: %s", body)
	}
}
