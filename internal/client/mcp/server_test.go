package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/futuretea/tickgo/internal/client/store"
)

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func runRPCRequests(t *testing.T, st *store.Store, lines ...string) ([]rpcResp, string) {
	t.Helper()
	input := strings.Join(lines, "\n") + "\n"
	var out, errBuf bytes.Buffer
	srv := NewServer(st, "0.1.0-test")
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out, &errBuf); err != nil {
		t.Fatalf("Serve failed: %v (stderr=%s)", err, errBuf.String())
	}
	rawLines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if strings.TrimSpace(out.String()) == "" {
		return nil, errBuf.String()
	}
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

func TestMCPHandshakeToolsAndErrorSemantics(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	resps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`,
		`{not-valid-json`,
		`{"jsonrpc":"2.0","id":4,"method":"unknown/method"}`,
	)
	// notifications/initialized MUST NOT emit a response, so 5 responses total.
	if len(resps) != 5 {
		t.Fatalf("expected 5 responses, got %d: %+v", len(resps), resps)
	}
	if resps[0].Error != nil || !strings.Contains(string(resps[0].Result), `"protocolVersion":"2025-03-26"`) {
		t.Fatalf("unexpected initialize resp: %+v", resps[0])
	}
	if resps[1].Error != nil {
		t.Fatalf("ping failed: %+v", resps[1])
	}
	var listRes struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(resps[2].Result, &listRes); err != nil || len(listRes.Tools) != 7 {
		t.Fatalf("expected 7 MCP tools, got %d (%s, err=%v)", len(listRes.Tools), string(resps[2].Result), err)
	}
	if resps[3].Error == nil || resps[3].Error.Code != -32700 {
		t.Fatalf("expected -32700 parse error, got %+v", resps[3])
	}
	if resps[4].Error == nil || resps[4].Error.Code != -32601 {
		t.Fatalf("expected -32601 method not found, got %+v", resps[4])
	}
}

func TestMCPAllSevenToolsEndToEnd(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 1. quick_add + batch_actions (dryRun + apply + forbidden delete) + search + get + context + review + undo
	resps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tickgo_quick_add","arguments":{"rawText":"明天 准备演示 !高 #演示","timezone":"UTC"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"forbidden","ops":[{"op":"delete_task","taskId":"x"}]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"dry run","dryRun":true,"ops":[{"op":"create_task","title":"Dry only"}]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"plan week","ops":[{"op":"create_task","title":"Write docs","dueDate":"2026-12-28","subtasks":["Draft","Polish"]}],"timezone":"UTC"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{"horizonDays":7,"timezone":"UTC"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"query":"Write docs","view":"all"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"tickgo_review_summary","arguments":{"days":7,"timezone":"UTC"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"tickgo_undo_batch","arguments":{}}}`,
	)
	if len(resps) != 8 {
		t.Fatalf("expected 8 responses, got %d", len(resps))
	}

	type toolResult struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	decodeTool := func(idx int) toolResult {
		var tr toolResult
		if err := json.Unmarshal(resps[idx].Result, &tr); err != nil {
			t.Fatalf("resp[%d] unmarshal toolResult failed: %v", idx, err)
		}
		return tr
	}

	if r := decodeTool(0); r.IsError || !strings.Contains(r.Content[0].Text, `"batchId"`) {
		t.Fatalf("tickgo_quick_add unexpected: %+v", r)
	}
	if r := decodeTool(1); !r.IsError {
		t.Fatalf("expected delete_task to return isError=true, got %+v", r)
	}
	if r := decodeTool(2); r.IsError || !strings.Contains(r.Content[0].Text, `"dryRun":true`) {
		t.Fatalf("dryRun batch unexpected: %+v", r)
	}
	if r := decodeTool(3); r.IsError || !strings.Contains(r.Content[0].Text, "Write docs") || !strings.Contains(r.Content[0].Text, `"batchId"`) {
		t.Fatalf("apply batch unexpected: %+v", r)
	}
	if r := decodeTool(4); r.IsError || !strings.Contains(r.Content[0].Text, `"todayDate"`) {
		t.Fatalf("workspace_context unexpected: %+v", r)
	}
	searchRes := decodeTool(5)
	if searchRes.IsError || !strings.Contains(searchRes.Content[0].Text, `"Write docs"`) {
		t.Fatalf("search_tasks unexpected: %+v", searchRes)
	}
	if r := decodeTool(6); r.IsError || !strings.Contains(r.Content[0].Text, `"focusSummary"`) {
		t.Fatalf("review_summary unexpected: %+v", r)
	}
	if r := decodeTool(7); r.IsError || !strings.Contains(r.Content[0].Text, `"deletedTasks"`) {
		t.Fatalf("undo_batch unexpected: %+v", r)
	}

	// Verify tickgo_get_task on the remaining quick_add task.
	tasks, err := st.ListTasks(ctx)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("expected 1 remaining task after undoing batch 4, got %d (%v)", len(tasks), err)
	}
	getResps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"tickgo_get_task","arguments":{"taskId":"`+tasks[0].ID+`"}}}`,
	)
	var getTR toolResult
	if err := json.Unmarshal(getResps[0].Result, &getTR); err != nil || getTR.IsError || !strings.Contains(getTR.Content[0].Text, tasks[0].ID) {
		t.Fatalf("tickgo_get_task unexpected: %+v (%v)", getTR, err)
	}
}

func TestMCPOversizedFrameRecoveryAndSearchFilters(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	tagUrgent, err := st.CreateTag(ctx, store.TagInput{Name: "Urgent"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		ListID: &workList.ID,
		Title:  "NOT OR AND NEAR work item",
		TagIDs: []string{tagUrgent.ID},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateTask(ctx, "Inbox unrelated task"); err != nil {
		t.Fatal(err)
	}

	oversized := `{"jsonrpc":"2.0","id":1,"method":"ping","params":"` + strings.Repeat("x", MaxMessageBytes+32) + `"}`
	resps, _ := runRPCRequests(t, st,
		oversized,
		`{"jsonrpc":"2.0","id":2,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"listId":"`+workList.ID+`"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"tagId":"`+tagUrgent.ID+`"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"view":"overdue"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"query":"NOT OR"}}}`,
	)
	if len(resps) != 6 {
		t.Fatalf("expected 6 responses, got %d", len(resps))
	}
	if resps[0].Error == nil || resps[0].Error.Code != -32600 {
		t.Fatalf("expected -32600 for oversized frame, got %+v", resps[0])
	}
	if resps[1].Error != nil {
		t.Fatalf("stream failed to recover after oversized frame: %+v", resps[1])
	}

	type toolResult struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	parseTR := func(idx int) toolResult {
		var tr toolResult
		if err := json.Unmarshal(resps[idx].Result, &tr); err != nil {
			t.Fatalf("resp[%d] unmarshal failed: %v", idx, err)
		}
		return tr
	}

	listTR := parseTR(2)
	if listTR.IsError || !strings.Contains(listTR.Content[0].Text, "work item") || strings.Contains(listTR.Content[0].Text, "Inbox unrelated") {
		t.Fatalf("listId filter bypassed in MCP search: %+v", listTR)
	}
	tagTR := parseTR(3)
	if tagTR.IsError || !strings.Contains(tagTR.Content[0].Text, "work item") || strings.Contains(tagTR.Content[0].Text, "Inbox unrelated") {
		t.Fatalf("tagId filter bypassed in MCP search: %+v", tagTR)
	}
	invalidViewTR := parseTR(4)
	if !invalidViewTR.IsError {
		t.Fatalf("expected invalid view=overdue to return isError=true, got %+v", invalidViewTR)
	}
	ftsKeywordTR := parseTR(5)
	if ftsKeywordTR.IsError || !strings.Contains(ftsKeywordTR.Content[0].Text, "NOT OR AND NEAR") {
		t.Fatalf("FTS5 keyword query failed: %+v", ftsKeywordTR)
	}
}
