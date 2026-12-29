package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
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

func TestMCPJSONRPCFramingAndToolCallProtocolValidation(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Valid notification MUST emit zero responses; all invalid frames MUST emit exact JSON-RPC error codes & safe IDs.
	cases := []struct {
		name      string
		line      string
		wantCode  int
		wantIDRaw string // JSON-encoded expected id
	}{
		{"null_frame", `null`, -32600, `null`},
		{"empty_array", `[]`, -32600, `null`},
		{"batch_array", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, -32600, `null`},
		{"number_frame", `123`, -32600, `null`},
		{"string_frame", `"hello"`, -32600, `null`},
		{"bool_frame", `true`, -32600, `null`},
		{"empty_object", `{}`, -32600, `null`},
		{"bad_version_no_id", `{"jsonrpc":"1.0","method":"ping"}`, -32600, `null`},
		{"missing_method_no_id", `{"jsonrpc":"2.0"}`, -32600, `null`},
		{"empty_method_no_id", `{"jsonrpc":"2.0","method":"   "}`, -32600, `null`},
		{"non_string_method_no_id", `{"jsonrpc":"2.0","method":123}`, -32600, `null`},
		{"non_string_jsonrpc_with_id", `{"jsonrpc":2,"id":10,"method":"ping"}`, -32600, `10`},
		{"bad_version_with_valid_id", `{"jsonrpc":"1.0","id":"req-1","method":"ping"}`, -32600, `"req-1"`},
		{"empty_method_with_valid_id", `{"jsonrpc":"2.0","id":7,"method":""}`, -32600, `7`},
		{"non_string_method_with_valid_id", `{"jsonrpc":"2.0","id":8,"method":42}`, -32600, `8`},
		{"null_id", `{"jsonrpc":"2.0","id":null,"method":"ping"}`, -32600, `null`},
		{"bool_id", `{"jsonrpc":"2.0","id":true,"method":"ping"}`, -32600, `null`},
		{"object_id", `{"jsonrpc":"2.0","id":{},"method":"ping"}`, -32600, `null`},
		{"array_id", `{"jsonrpc":"2.0","id":[1],"method":"ping"}`, -32600, `null`},
		{"syntax_parse_error", `{broken`, -32700, `null`},
		{"tools_call_omitted_params", `{"jsonrpc":"2.0","id":20,"method":"tools/call"}`, -32602, `20`},
		{"tools_call_null_params", `{"jsonrpc":"2.0","id":21,"method":"tools/call","params":null}`, -32602, `21`},
		{"tools_call_array_params", `{"jsonrpc":"2.0","id":22,"method":"tools/call","params":[]}`, -32602, `22`},
		{"tools_call_missing_name", `{"jsonrpc":"2.0","id":23,"method":"tools/call","params":{"arguments":{}}}`, -32602, `23`},
		{"tools_call_blank_name", `{"jsonrpc":"2.0","id":231,"method":"tools/call","params":{"name":"   ","arguments":{}}}`, -32602, `231`},
		{"tools_call_non_string_name", `{"jsonrpc":"2.0","id":24,"method":"tools/call","params":{"name":123}}`, -32602, `24`},
		{"tools_call_unknown_tool", `{"jsonrpc":"2.0","id":25,"method":"tools/call","params":{"name":"tickgo_nonexistent","arguments":{}}}`, -32602, `25`},
		{"tools_call_null_arguments", `{"jsonrpc":"2.0","id":26,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":null}}`, -32602, `26`},
		{"tools_call_array_arguments", `{"jsonrpc":"2.0","id":27,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":[]}}`, -32602, `27`},
		{"tools_call_string_arguments", `{"jsonrpc":"2.0","id":28,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":"bad"}}`, -32602, `28`},
		{"tools_call_number_arguments", `{"jsonrpc":"2.0","id":29,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":42}}`, -32602, `29`},
		{"tools_call_bool_arguments", `{"jsonrpc":"2.0","id":291,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":true}}`, -32602, `291`},
	}

	lines := make([]string, 0, len(cases)+4)
	lines = append(lines, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	for _, tc := range cases {
		lines = append(lines, tc.line)
	}
	// Edge valid IDs (0 and "") and omitted arguments on a zero-arg tool MUST succeed.
	lines = append(lines,
		`{"jsonrpc":"2.0","id":0,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":"","method":"ping"}`,
		`{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"tickgo_workspace_context"}}`,
	)

	resps, _ := runRPCRequests(t, st, lines...)
	if len(resps) != len(cases)+3 {
		t.Fatalf("expected %d responses (excluding 1 valid notification), got %d", len(cases)+3, len(resps))
	}
	for i, tc := range cases {
		r := resps[i]
		if r.Error == nil || r.Error.Code != tc.wantCode {
			t.Errorf("case %s: error=%+v, want code %d", tc.name, r.Error, tc.wantCode)
		}
		if len(r.Result) != 0 {
			t.Errorf("case %s: protocol error unexpectedly included result=%s", tc.name, string(r.Result))
		}
		gotID, _ := json.Marshal(r.ID)
		if string(gotID) != tc.wantIDRaw {
			t.Errorf("case %s: id=%s, want %s", tc.name, string(gotID), tc.wantIDRaw)
		}
	}

	for idx, wantID := range map[int]string{len(cases): "0", len(cases) + 1: `""`, len(cases) + 2: "30"} {
		r := resps[idx]
		if r.Error != nil {
			t.Errorf("valid resp[%d] unexpectedly failed: %+v", idx, r.Error)
		}
		gotID, _ := json.Marshal(r.ID)
		if string(gotID) != wantID {
			t.Errorf("valid resp[%d] id=%s, want %s", idx, string(gotID), wantID)
		}
	}
	var omittedArgsResult struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resps[len(cases)+2].Result, &omittedArgsResult); err != nil {
		t.Fatalf("omitted-arguments result unmarshal failed: %v", err)
	}
	if omittedArgsResult.IsError || len(omittedArgsResult.Content) == 0 || !strings.Contains(omittedArgsResult.Content[0].Text, `"todayDate"`) {
		t.Fatalf("omitted-arguments tools/call must succeed without isError, got: %+v", omittedArgsResult)
	}
}

func runRPCRequestsWithTZ(t *testing.T, st *store.Store, defaultTZ string, lines ...string) ([]rpcResp, string) {
	t.Helper()
	input := strings.Join(lines, "\n") + "\n"
	var out, errBuf bytes.Buffer
	srv := NewServer(st, "0.1.0-test").WithDefaultTimezone(defaultTZ)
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

func TestMCPDefaultTimezoneAcrossAllFiveTools(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Pacific/Kiritimati (UTC+14) and Pacific/Honolulu (UTC-10) are 24 hours apart,
	// so their calendar dates differ deterministically at every instant of the year.
	kiritimatiToday := time.Now().In(domain.ResolveLocation("Pacific/Kiritimati")).Format("2006-01-02")
	honoluluToday := time.Now().In(domain.ResolveLocation("Pacific/Honolulu")).Format("2006-01-02")
	if kiritimatiToday == honoluluToday {
		t.Fatalf("test invariant violated: Pacific/Kiritimati and Pacific/Honolulu must differ in calendar date")
	}

	// Seed a task strictly between end-of-today(Pacific/Kiritimati) and end-of-today(UTC).
	// Since UTC+14 and UTC+0 end-of-day always differ by 10h or 14h, midpoint is included in
	// view="today" for the later-ending zone and excluded in the earlier-ending zone 24/7.
	nowMs := time.Now().UnixMilli()
	endKiritimati := domain.EndOfDayMs(nowMs, "Pacific/Kiritimati", 0)
	endUTC := domain.EndOfDayMs(nowMs, "UTC", 0)
	midDue := (endKiritimati + endUTC) / 2
	if _, err := st.CreateTaskWithInput(ctx, store.TaskCreateInput{
		Title:   "TZBoundaryMidpointTask",
		DueAtMs: &midDue,
	}); err != nil {
		t.Fatal(err)
	}
	wantInKiritimati := midDue <= endKiritimati
	wantInUTC := midDue <= endUTC
	if wantInKiritimati == wantInUTC {
		t.Fatalf("test invariant violated: midDue must fall on opposite sides of Kiritimati vs UTC end-of-day")
	}

	resps, _ := runRPCRequestsWithTZ(t, st, "  Pacific/Kiritimati  ",
		// 1-3: tickgo_workspace_context (omitted, whitespace-only fallback, explicit override)
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{"timezone":"   "}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_workspace_context","arguments":{"timezone":"Pacific/Honolulu"}}}`,
		// 4-5: tickgo_review_summary (default --tz vs explicit override)
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_review_summary","arguments":{"days":7}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"tickgo_review_summary","arguments":{"days":7,"timezone":"Pacific/Honolulu"}}}`,
		// 6-7: tickgo_quick_add (default --tz vs explicit override)
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"tickgo_quick_add","arguments":{"rawText":"今天 Kiritimati QuickAdd"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"tickgo_quick_add","arguments":{"rawText":"今天 Honolulu QuickAdd","timezone":"Pacific/Honolulu"}}}`,
		// 8-9: tickgo_batch_actions (default --tz vs explicit override)
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"default tz batch","ops":[{"op":"create_task","title":"Batch Kiritimati","dueDate":"`+kiritimatiToday+`"}]}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"override tz batch","timezone":"Pacific/Honolulu","ops":[{"op":"create_task","title":"Batch Honolulu","dueDate":"`+honoluluToday+`"}]}}}`,
		// 10-11: tickgo_search_tasks view="today" (default Kiritimati vs explicit UTC override)
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"view":"today","query":"TZBoundaryMidpointTask"}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"view":"today","query":"TZBoundaryMidpointTask","timezone":"UTC"}}}`,
	)
	if len(resps) != 11 {
		t.Fatalf("expected 11 responses, got %d", len(resps))
	}

	decodeText := func(r rpcResp, label string) string {
		if r.Error != nil {
			t.Fatalf("%s unexpected RPC error: %+v", label, r.Error)
		}
		var tr struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		}
		if err := json.Unmarshal(r.Result, &tr); err != nil || tr.IsError || len(tr.Content) == 0 {
			t.Fatalf("%s unexpected tool result: %s (err=%v)", label, string(r.Result), err)
		}
		return tr.Content[0].Text
	}

	for _, idx := range []int{0, 1} {
		got := decodeText(resps[idx], "workspace_context default")
		if !strings.Contains(got, `"todayDate":"`+kiritimatiToday+`"`) || !strings.Contains(got, `"timezone":"Pacific/Kiritimati"`) {
			t.Fatalf("workspace_context default/blank tz[%d]: got %s, want todayDate=%s timezone=Pacific/Kiritimati", idx, got, kiritimatiToday)
		}
	}
	if got := decodeText(resps[2], "workspace_context override"); !strings.Contains(got, `"todayDate":"`+honoluluToday+`"`) || !strings.Contains(got, `"timezone":"Pacific/Honolulu"`) {
		t.Fatalf("workspace_context override tz: got %s, want todayDate=%s timezone=Pacific/Honolulu", got, honoluluToday)
	}
	if got := decodeText(resps[3], "review_summary default"); !strings.Contains(got, `"periodEndDate":"`+kiritimatiToday+`"`) || !strings.Contains(got, `"timezone":"Pacific/Kiritimati"`) {
		t.Fatalf("review_summary default tz: got %s, want periodEndDate=%s", got, kiritimatiToday)
	}
	if got := decodeText(resps[4], "review_summary override"); !strings.Contains(got, `"periodEndDate":"`+honoluluToday+`"`) || !strings.Contains(got, `"timezone":"Pacific/Honolulu"`) {
		t.Fatalf("review_summary override tz: got %s, want periodEndDate=%s", got, honoluluToday)
	}
	if got := decodeText(resps[5], "quick_add default"); !strings.Contains(got, `"dueTz":"Pacific/Kiritimati"`) {
		t.Fatalf("quick_add default tz: got %s", got)
	}
	if got := decodeText(resps[6], "quick_add override"); !strings.Contains(got, `"dueTz":"Pacific/Honolulu"`) {
		t.Fatalf("quick_add override tz: got %s", got)
	}
	if got := decodeText(resps[7], "batch_actions default"); !strings.Contains(got, `"batchId"`) {
		t.Fatalf("batch_actions default tz failed: %s", got)
	}
	if got := decodeText(resps[8], "batch_actions override"); !strings.Contains(got, `"batchId"`) {
		t.Fatalf("batch_actions override tz failed: %s", got)
	}

	tasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundBatchTZ := map[string]string{}
	for _, task := range tasks {
		if task.Title == "Batch Kiritimati" || task.Title == "Batch Honolulu" {
			foundBatchTZ[task.Title] = task.DueTZ
		}
	}
	if foundBatchTZ["Batch Kiritimati"] != "Pacific/Kiritimati" || foundBatchTZ["Batch Honolulu"] != "Pacific/Honolulu" {
		t.Fatalf("batch_actions dueTz mismatch: %+v", foundBatchTZ)
	}

	gotKiritimatiSearch := decodeText(resps[9], "search_tasks default Kiritimati")
	if strings.Contains(gotKiritimatiSearch, `"TZBoundaryMidpointTask"`) != wantInKiritimati {
		t.Fatalf("search_tasks view=today default tz (Pacific/Kiritimati): wantPresent=%v, got %s", wantInKiritimati, gotKiritimatiSearch)
	}
	gotUTCSearchOverride := decodeText(resps[10], "search_tasks override UTC")
	if strings.Contains(gotUTCSearchOverride, `"TZBoundaryMidpointTask"`) != wantInUTC {
		t.Fatalf("search_tasks view=today explicit override (UTC): wantPresent=%v, got %s", wantInUTC, gotUTCSearchOverride)
	}

	// Second server with defaultTZ="UTC" ensures reverting effectiveTimezone in toolSearchTasks
	// fails 24/7 regardless of host OS timezone (since wantInKiritimati != wantInUTC always).
	utcResps, _ := runRPCRequestsWithTZ(t, st, "UTC",
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"tickgo_search_tasks","arguments":{"view":"today","query":"TZBoundaryMidpointTask"}}}`,
	)
	if len(utcResps) != 1 {
		t.Fatalf("expected 1 UTC server response, got %d", len(utcResps))
	}
	gotUTCDefaultSearch := decodeText(utcResps[0], "search_tasks default UTC")
	if strings.Contains(gotUTCDefaultSearch, `"TZBoundaryMidpointTask"`) != wantInUTC {
		t.Fatalf("search_tasks view=today default tz (UTC): wantPresent=%v, got %s", wantInUTC, gotUTCDefaultSearch)
	}
}

func TestMCPToolAnnotationsExplicitJSONAndReadOnlyGuard(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	resps, _ := runRPCRequests(t, st, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if len(resps) != 1 || resps[0].Error != nil {
		t.Fatalf("tools/list failed: %+v", resps)
	}
	var raw struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(resps[0].Result, &raw); err != nil {
		t.Fatalf("unmarshal tools/list raw failed: %v", err)
	}
	if len(raw.Tools) != 7 {
		t.Fatalf("expected 7 tools, got %d", len(raw.Tools))
	}

	wantReadOnly := map[string]bool{
		"tickgo_workspace_context": true,
		"tickgo_search_tasks":      true,
		"tickgo_get_task":          true,
		"tickgo_review_summary":    true,
		"tickgo_quick_add":         false,
		"tickgo_batch_actions":     false,
		"tickgo_undo_batch":        false,
	}
	for _, tool := range raw.Tools {
		name, _ := tool["name"].(string)
		expectedRO, known := wantReadOnly[name]
		if !known {
			t.Fatalf("unexpected tool %q", name)
		}
		ann, ok := tool["annotations"].(map[string]any)
		if !ok {
			t.Fatalf("tool %q missing annotations object: %+v", name, tool)
		}
		for _, key := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, exists := ann[key]; !exists {
				t.Fatalf("tool %q annotations missing explicit key %q (must not omitempty): %+v", name, key, ann)
			}
		}
		if ann["readOnlyHint"] != expectedRO {
			t.Fatalf("tool %q readOnlyHint = %v, want %v", name, ann["readOnlyHint"], expectedRO)
		}
		if ann["destructiveHint"] != false {
			t.Fatalf("tool %q destructiveHint = %v, want false", name, ann["destructiveHint"])
		}
		if ann["idempotentHint"] != expectedRO {
			t.Fatalf("tool %q idempotentHint = %v, want %v", name, ann["idempotentHint"], expectedRO)
		}
		if ann["openWorldHint"] != false {
			t.Fatalf("tool %q openWorldHint = %v, want false", name, ann["openWorldHint"])
		}
	}

	// Verify schema specifically exposes listId on tickgo_review_summary and extended ActionOp fields on tickgo_batch_actions.
	toolsByName := make(map[string]map[string]any, len(raw.Tools))
	for _, tool := range raw.Tools {
		if name, _ := tool["name"].(string); name != "" {
			toolsByName[name] = tool
		}
	}
	revSchema, _ := toolsByName["tickgo_review_summary"]["inputSchema"].(map[string]any)
	revProps, _ := revSchema["properties"].(map[string]any)
	if _, ok := revProps["listId"]; !ok {
		t.Fatalf("tickgo_review_summary inputSchema.properties missing listId: %+v", revProps)
	}
	batchSchema, _ := toolsByName["tickgo_batch_actions"]["inputSchema"].(map[string]any)
	batchProps, _ := batchSchema["properties"].(map[string]any)
	opsProp, _ := batchProps["ops"].(map[string]any)
	opsItems, _ := opsProp["items"].(map[string]any)
	opProps, _ := opsItems["properties"].(map[string]any)
	for _, field := range []string{"startDate", "startAtMs", "durationMin", "clearTimeBlock", "remindDate", "remindAtMs", "clearRemind", "appendNotes", "completedDate", "completedAtMs"} {
		if _, ok := opProps[field]; !ok {
			t.Fatalf("tickgo_batch_actions ops.items.properties missing %q: %+v", field, opProps)
		}
	}

	// End-to-end MCP list-filtered review and extended batch_actions with appendNotes + timeblock.
	workList, err := st.CreateList(ctx, store.ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	personalList, err := st.CreateList(ctx, store.ListInput{Name: "Personal"})
	if err != nil {
		t.Fatal(err)
	}
	callResps, _ := runRPCRequests(t, st,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"tickgo_batch_actions","arguments":{"summary":"work and personal","timezone":"UTC","ops":[{"op":"create_task","ref":"w1","title":"Work item","listId":"`+workList.ID+`","startDate":"2026-12-30 10:00","durationMin":90,"remindDate":"2026-12-30 09:55","notes":"base"},{"op":"update_task","taskId":"@w1","appendNotes":"extra"},{"op":"complete_task","taskId":"@w1"},{"op":"create_task","title":"Personal item","listId":"`+personalList.ID+`","status":"done"}]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"tickgo_review_summary","arguments":{"days":7,"listId":"`+workList.ID+`","timezone":"UTC"}}}`,
	)
	if len(callResps) != 2 || callResps[0].Error != nil || callResps[1].Error != nil {
		t.Fatalf("unexpected MCP call responses: %+v", callResps)
	}
	var toolRes struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(callResps[1].Result, &toolRes); err != nil || toolRes.IsError || len(toolRes.Content) == 0 {
		t.Fatalf("unexpected review_summary toolResult: %+v (err=%v)", toolRes, err)
	}
	revText := toolRes.Content[0].Text
	if !strings.Contains(revText, `"Work item"`) || !strings.Contains(revText, `"listName":"Work"`) || strings.Contains(revText, `"Personal item"`) {
		t.Fatalf("expected work-only review summary, got: %s", revText)
	}
	allTasks, err := st.ListTasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var foundWork bool
	for _, tk := range allTasks {
		if tk.Title == "Work item" {
			foundWork = true
			if tk.Notes != "base\nextra" || tk.StartAtMs == nil || tk.DurationMin != 90 || tk.RemindAtMs == nil {
				t.Fatalf("unexpected Work item after MCP batch: %+v", tk)
			}
		}
	}
	if !foundWork {
		t.Fatalf("Work item not found in store")
	}
}
