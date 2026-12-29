package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/futuretea/tickgo/internal/client/store"
)

func runRPCRequestsWithServer(t *testing.T, srv *Server, lines ...string) ([]rpcResp, string) {
	t.Helper()
	input := strings.Join(lines, "\n") + "\n"
	var out, errBuf bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out, &errBuf); err != nil {
		t.Fatalf("Serve failed: %v (stderr=%s)", err, errBuf.String())
	}
	if strings.TrimSpace(out.String()) == "" {
		return nil, errBuf.String()
	}
	rawLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	resps := make([]rpcResp, 0, len(rawLines))
	for _, line := range rawLines {
		var r rpcResp
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("stdout contained non-JSON-RPC line %q: %v", line, err)
		}
		resps = append(resps, r)
	}
	return resps, errBuf.String()
}

func decodeToolCallResult(t *testing.T, resp rpcResp) (string, bool) {
	t.Helper()
	if resp.Error != nil {
		t.Fatalf("expected tool result, got JSON-RPC error: %+v", resp.Error)
	}
	var tr struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resp.Result, &tr); err != nil || len(tr.Content) == 0 {
		t.Fatalf("decode toolCallResult failed: %v (raw=%s)", err, string(resp.Result))
	}
	return tr.Content[0].Text, tr.IsError
}

func TestMCPSchemaAdditionsAndRecentBatchLimit(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Seed 8 prior batches.
	for i := 1; i <= 8; i++ {
		if _, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
			Source:  "mcp",
			Summary: fmt.Sprintf("seed batch %d", i),
			Ops:     []store.ActionOp{{Op: store.OpQuickAdd, RawText: fmt.Sprintf("Seed task %d", i)}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	resps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"create styled list","ops":[{"op":"create_list","name":"Styled","color":"#10b981","icon":"rocket"}]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{"recentBatchLimit":8}}}`,
	)
	if len(resps) != 3 {
		t.Fatalf("expected 3 responses, got %d", len(resps))
	}

	// Verify schema exposes color, icon, recentBatchLimit, and offset while preserving all 7 tools.
	var listRes struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(resps[0].Result, &listRes); err != nil {
		t.Fatal(err)
	}
	if len(listRes.Tools) != 7 {
		t.Fatalf("expected 7 tools, got %d", len(listRes.Tools))
	}
	byName := map[string]map[string]any{}
	for _, tool := range listRes.Tools {
		name, _ := tool["name"].(string)
		byName[name] = tool
	}

	ctxProps := byName["tickgo_workspace_context"]["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if _, ok := ctxProps["recentBatchLimit"]; !ok {
		t.Fatalf("tickgo_workspace_context schema missing recentBatchLimit: %+v", ctxProps)
	}
	searchProps := byName["tickgo_search_tasks"]["inputSchema"].(map[string]any)["properties"].(map[string]any)
	if _, ok := searchProps["offset"]; !ok {
		t.Fatalf("tickgo_search_tasks schema missing offset: %+v", searchProps)
	}
	batchOpProps := byName["tickgo_batch_actions"]["inputSchema"].(map[string]any)["properties"].(map[string]any)["ops"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	for _, f := range []string{"color", "icon"} {
		if _, ok := batchOpProps[f]; !ok {
			t.Fatalf("tickgo_batch_actions ops schema missing %q: %+v", f, batchOpProps)
		}
	}

	// Verify list created with color & icon persisted.
	_, batchErr := decodeToolCallResult(t, resps[1])
	if batchErr {
		t.Fatalf("create_list with color/icon failed: %s", string(resps[1].Result))
	}
	lists, err := st.ListLists(ctx)
	if err != nil || len(lists) != 1 || lists[0].Color != "#10b981" || lists[0].Icon != "rocket" {
		t.Fatalf("expected persisted color/icon on list, got %+v (err=%v)", lists, err)
	}

	// Verify recentBatchLimit=8 returns latest 8 batches (out of 9 total).
	ctxText, ctxErr := decodeToolCallResult(t, resps[2])
	if ctxErr {
		t.Fatalf("workspace_context failed: %s", ctxText)
	}
	var ws struct {
		RecentBatches []store.ActionBatchSummary `json:"recentBatches"`
	}
	if err := json.Unmarshal([]byte(ctxText), &ws); err != nil {
		t.Fatal(err)
	}
	if len(ws.RecentBatches) != 8 {
		t.Fatalf("expected 8 recent batches with recentBatchLimit=8, got %d", len(ws.RecentBatches))
	}
}

func TestMCPSearchTasksOffsetPagination(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for i := 1; i <= 5; i++ {
		if _, err := st.CreateTask(ctx, fmt.Sprintf("Paged task %d", i)); err != nil {
			t.Fatal(err)
		}
	}

	maxOffStr := strconv.Itoa(math.MaxInt)
	resps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"limit":2,"offset":0}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"limit":2,"offset":2}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"limit":2,"offset":4}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"limit":2,"offset":10}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"limit":50,"offset":`+maxOffStr+`}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"offset":-1}}}`,
	)
	if len(resps) != 6 {
		t.Fatalf("expected 6 responses, got %d", len(resps))
	}

	type searchPayload struct {
		Total     int              `json:"total"`
		Offset    int              `json:"offset"`
		Truncated bool             `json:"truncated"`
		Tasks     []store.TaskView `json:"tasks"`
	}
	wantPages := []struct {
		offset    int
		count     int
		truncated bool
	}{
		{0, 2, true},
		{2, 2, true},
		{4, 1, false},
		{10, 0, false},
		{math.MaxInt, 0, false},
	}

	seenIDs := map[string]bool{}
	for idx, want := range wantPages {
		text, isErr := decodeToolCallResult(t, resps[idx])
		if isErr {
			t.Fatalf("page %d unexpected tool error: %s", idx, text)
		}
		if want.count == 0 && !strings.Contains(text, `"tasks":[]`) {
			t.Fatalf("page %d expected empty JSON array [] (not null), got %s", idx, text)
		}
		var p searchPayload
		if err := json.Unmarshal([]byte(text), &p); err != nil {
			t.Fatalf("page %d unmarshal failed: %v", idx, err)
		}
		if p.Total != 5 || p.Offset != want.offset || p.Truncated != want.truncated || len(p.Tasks) != want.count {
			t.Fatalf("page %d: got total=%d offset=%d truncated=%v len=%d, want total=5 offset=%d truncated=%v len=%d",
				idx, p.Total, p.Offset, p.Truncated, len(p.Tasks), want.offset, want.truncated, want.count)
		}
		for _, tk := range p.Tasks {
			if seenIDs[tk.ID] {
				t.Fatalf("duplicate task %s across pages", tk.ID)
			}
			seenIDs[tk.ID] = true
		}
	}
	if len(seenIDs) != 5 {
		t.Fatalf("expected all 5 unique tasks across pages, got %d", len(seenIDs))
	}

	// Negative offset returns validation_error.
	negText, negErr := decodeToolCallResult(t, resps[5])
	if !negErr || !strings.Contains(negText, `"code":"validation_error"`) {
		t.Fatalf("expected validation_error for negative offset, got isErr=%v text=%s", negErr, negText)
	}
}

func TestMCPUndoConflictStructuredPayload(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	task, err := st.CreateTask(ctx, "Before batch")
	if err != nil {
		t.Fatal(err)
	}
	title1 := "From batch"
	batchRes, err := st.ApplyActionBatch(ctx, store.ActionBatchInput{
		Source:  "mcp",
		Summary: "rename",
		Ops:     []store.ActionOp{{Op: store.OpUpdateTask, TaskID: task.ID, Title: &title1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	title2 := "Concurrent manual edit"
	if _, err := st.UpdateTask(ctx, task.ID, store.TaskUpdateInput{Title: &title2}); err != nil {
		t.Fatal(err)
	}

	resps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tickgo_undo_batch","arguments":{}}}`,
	)
	text, isErr := decodeToolCallResult(t, resps[0])
	if !isErr {
		t.Fatalf("expected isError=true for undo conflict, got %s", text)
	}
	var payload struct {
		Code      string                   `json:"code"`
		Error     string                   `json:"error"`
		Hint      string                   `json:"hint"`
		BatchID   string                   `json:"batchId"`
		Conflicts []store.UndoConflictItem `json:"conflicts"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("unmarshal undo conflict payload: %v (%s)", err, text)
	}
	if payload.Code != "undo_conflict" || payload.BatchID != batchRes.BatchID || len(payload.Conflicts) == 0 {
		t.Fatalf("expected structured batchId=%q & conflicts, got %+v", batchRes.BatchID, payload)
	}
	if payload.Conflicts[0].EntityType != "task" || payload.Conflicts[0].EntityID != task.ID {
		t.Fatalf("unexpected conflict item: %+v", payload.Conflicts[0])
	}
}

func TestMCPReadOnlyModeBlocksAllMutations(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "mcp-readonly.db")

	seedSt, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	task, err := seedSt.CreateTask(ctx, "Existing task")
	if err != nil {
		t.Fatal(err)
	}
	if err := seedSt.Close(); err != nil {
		t.Fatal(err)
	}

	// Independent pre-opened observer connection to verify PRAGMA data_version never advances.
	observerSt, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer observerSt.Close()

	beforeDataVer, err := observerSt.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	beforeStats, err := observerSt.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}

	roSt, err := store.OpenReadOnly(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer roSt.Close()

	srv := NewServer(roSt, "0.1.0-test").WithReadOnly(true)
	resps, stderr := runRPCRequestsWithServer(t, srv,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_get_task","arguments":{"taskId":"`+task.ID+`"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tickgo_quick_add","arguments":{"rawText":"Should be blocked"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"dry run blocked","dryRun":true,"ops":[{"op":"quick_add","rawText":"Dry run"}]}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"apply blocked","dryRun":false,"ops":[{"op":"quick_add","rawText":"Apply"}]}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"tickgo_undo_batch","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"tickgo_does_not_exist","arguments":{}}}`,
	)
	if len(resps) != 8 {
		t.Fatalf("expected 8 responses, got %d", len(resps))
	}

	// 1. tools/list exposes ONLY the 4 read-only tools.
	var listRes struct {
		Tools []struct {
			Name        string          `json:"name"`
			Annotations toolAnnotations `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resps[0].Result, &listRes); err != nil {
		t.Fatal(err)
	}
	if len(listRes.Tools) != 4 {
		t.Fatalf("expected exactly 4 read-only tools in tools/list, got %d: %+v", len(listRes.Tools), listRes.Tools)
	}
	for _, tl := range listRes.Tools {
		if !tl.Annotations.ReadOnlyHint {
			t.Fatalf("non-read-only tool %q exposed in read-only mode", tl.Name)
		}
	}

	// 2. Read-only tool calls succeed.
	for _, idx := range []int{1, 2} {
		if text, isErr := decodeToolCallResult(t, resps[idx]); isErr || !strings.Contains(text, task.ID) {
			t.Fatalf("read-only call %d failed: isErr=%v text=%s", idx, isErr, text)
		}
	}

	// 3. Direct write-tool invocations (including dryRun=true) return deterministic read_only_mode errors.
	for _, idx := range []int{3, 4, 5, 6} {
		text, isErr := decodeToolCallResult(t, resps[idx])
		if !isErr || !strings.Contains(text, `"code":"read_only_mode"`) {
			t.Fatalf("write call %d expected read_only_mode tool error, got isErr=%v text=%s", idx, isErr, text)
		}
	}
	if !strings.Contains(stderr, "read-only") {
		t.Fatalf("expected read-only diagnostic log on stderr, got %q", stderr)
	}

	// 4. Unknown tool still returns JSON-RPC -32602.
	if resps[7].Error == nil || resps[7].Error.Code != -32602 {
		t.Fatalf("unknown tool expected JSON-RPC -32602, got %+v", resps[7])
	}

	// 5. Independent observer verifies DB & PRAGMA data_version are untouched.
	afterDataVer, err := observerSt.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	afterStats, err := observerSt.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if afterDataVer != beforeDataVer || afterStats != beforeStats {
		t.Fatalf("read-only MCP mutated DB: data_version %d->%d stats %+v->%+v", beforeDataVer, afterDataVer, beforeStats, afterStats)
	}
}
