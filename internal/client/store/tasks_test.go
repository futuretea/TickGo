package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
	"github.com/futuretea/tickgo/internal/syncproto"
)

func TestListsTagsSubtasksAndSmartViews(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, ListInput{Name: "Work", Color: "#ef4444"})
	if err != nil {
		t.Fatalf("CreateList failed: %v", err)
	}
	tagUrgent, err := st.CreateTag(ctx, TagInput{Name: "#Urgent"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	// Duplicate normalized tag returns existing tag instead of failing.
	tagDup, err := st.CreateTag(ctx, TagInput{Name: "urgent"})
	if err != nil || tagDup.ID != tagUrgent.ID {
		t.Fatalf("expected deduplicated tag ID %s, got (%+v, %v)", tagUrgent.ID, tagDup, err)
	}

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	yesterdayMs := now.AddDate(0, 0, -1).UnixMilli()
	in3DaysMs := now.AddDate(0, 0, 3).UnixMilli()
	in10DaysMs := now.AddDate(0, 0, 10).UnixMilli()

	// Inbox task (overdue)
	tInbox, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:    "去超市买牛奶",
		Priority: domain.PriorityHigh,
		DueAtMs:  &yesterdayMs,
		TagIDs:   []string{tagUrgent.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput inbox failed: %v", err)
	}

	// Work list task due in 3 days
	tWork, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:   &workList.ID,
		Title:    "Prepare C++ benchmark report",
		Notes:    "Include latency P99 numbers",
		Priority: domain.PriorityMedium,
		DueAtMs:  &in3DaysMs,
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput work failed: %v", err)
	}

	// Work list task due in 10 days
	if _, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:   &workList.ID,
		Title:    "Quarterly roadmap",
		Priority: domain.PriorityLow,
		DueAtMs:  &in10DaysMs,
	}); err != nil {
		t.Fatalf("CreateTaskWithInput far future failed: %v", err)
	}

	// Subtasks on tInbox
	s1, err := st.CreateSubtask(ctx, tInbox.ID, "全脂牛奶")
	if err != nil {
		t.Fatalf("CreateSubtask 1 failed: %v", err)
	}
	if _, err := st.CreateSubtask(ctx, tInbox.ID, "燕麦奶"); err != nil {
		t.Fatalf("CreateSubtask 2 failed: %v", err)
	}
	if _, err := st.ToggleSubtask(ctx, s1.ID); err != nil {
		t.Fatalf("ToggleSubtask failed: %v", err)
	}

	// Smart views
	todayViews, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewToday, NowMs: now.UnixMilli(), Timezone: "UTC"})
	if err != nil || len(todayViews) != 1 || todayViews[0].ID != tInbox.ID {
		t.Fatalf("Today view = (%+v, %v), want [tInbox]", todayViews, err)
	}
	if todayViews[0].SubtaskCount != 2 || todayViews[0].SubtaskDoneCount != 1 {
		t.Fatalf("subtask counts = %d/%d, want 1/2", todayViews[0].SubtaskDoneCount, todayViews[0].SubtaskCount)
	}
	if len(todayViews[0].TagIDs) != 1 || todayViews[0].TagIDs[0] != tagUrgent.ID {
		t.Fatalf("tagIds = %v, want [%s]", todayViews[0].TagIDs, tagUrgent.ID)
	}

	next7Views, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewNext7Days, NowMs: now.UnixMilli(), Timezone: "UTC"})
	if err != nil || len(next7Views) != 2 {
		t.Fatalf("Next7Days count = %d (err=%v), want 2", len(next7Views), err)
	}

	// Search: Chinese 2-char query AND English with special punctuation (C++)
	cnRes, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "牛奶"})
	if err != nil || len(cnRes) != 1 || cnRes[0].ID != tInbox.ID {
		t.Fatalf("Chinese search '牛奶' = (%+v, %v), want [tInbox]", cnRes, err)
	}
	cppRes, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "C++"})
	if err != nil || len(cppRes) != 1 || cppRes[0].ID != tWork.ID {
		t.Fatalf("Special-char search 'C++' = (%+v, %v), want [tWork]", cppRes, err)
	}

	// Sidebar counts
	counts, err := st.SidebarCounts(ctx, now.UnixMilli(), "UTC")
	if err != nil {
		t.Fatalf("SidebarCounts failed: %v", err)
	}
	if counts.Inbox != 1 || counts.Today != 1 || counts.Next7Days != 2 || counts.All != 3 || counts.ByList[workList.ID] != 2 || counts.ByTag[tagUrgent.ID] != 1 {
		t.Fatalf("unexpected sidebar counts: %+v", counts)
	}

	// Deleting Work list moves its tasks back to Inbox instead of dropping them.
	if err := st.DeleteList(ctx, workList.ID); err != nil {
		t.Fatalf("DeleteList failed: %v", err)
	}
	inboxAfter, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewInbox})
	if err != nil || len(inboxAfter) != 3 {
		t.Fatalf("Inbox count after DeleteList = %d (err=%v), want 3", len(inboxAfter), err)
	}
}

func TestRecurringTaskCompletionSpawnsNextOccurrence(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tag, err := st.CreateTag(ctx, TagInput{Name: "Weekly"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}

	due := time.Date(2026, 6, 15, 17, 0, 0, 0, time.UTC).UnixMilli()
	remind := due - int64(30*time.Minute/time.Millisecond)
	ruleStr, err := (&domain.Recurrence{Freq: domain.FreqWeekly, Interval: 1}).Encode()
	if err != nil {
		t.Fatalf("Encode recurrence failed: %v", err)
	}

	task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:          "Write weekly status update",
		Priority:       domain.PriorityHigh,
		DueAtMs:        &due,
		DueTZ:          "UTC",
		RemindAtMs:     &remind,
		RecurrenceRule: ruleStr,
		TagIDs:         []string{tag.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}
	sub, err := st.CreateSubtask(ctx, task.ID, "Collect metrics")
	if err != nil {
		t.Fatalf("CreateSubtask failed: %v", err)
	}
	if _, err := st.ToggleSubtask(ctx, sub.ID); err != nil {
		t.Fatalf("ToggleSubtask failed: %v", err)
	}

	res, err := st.ToggleTaskComplete(ctx, task.ID, "UTC")
	if err != nil {
		t.Fatalf("ToggleTaskComplete failed: %v", err)
	}
	if res.Task.Status != domain.StatusDone || res.SpawnedTask == nil {
		t.Fatalf("expected done task and spawned next occurrence, got %+v", res)
	}

	wantNextDue := time.Date(2026, 6, 22, 17, 0, 0, 0, time.UTC).UnixMilli()
	if res.SpawnedTask.DueAtMs == nil || *res.SpawnedTask.DueAtMs != wantNextDue {
		t.Fatalf("spawned DueAtMs = %v, want %d", res.SpawnedTask.DueAtMs, wantNextDue)
	}
	wantNextRemind := wantNextDue - int64(30*time.Minute/time.Millisecond)
	if res.SpawnedTask.RemindAtMs == nil || *res.SpawnedTask.RemindAtMs != wantNextRemind {
		t.Fatalf("spawned RemindAtMs = %v, want %d", res.SpawnedTask.RemindAtMs, wantNextRemind)
	}

	detail, err := st.GetTaskDetail(ctx, res.SpawnedTask.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail spawned failed: %v", err)
	}
	if len(detail.TagIDs) != 1 || detail.TagIDs[0] != tag.ID {
		t.Fatalf("spawned tagIds = %v, want [%s]", detail.TagIDs, tag.ID)
	}
	if len(detail.Subtasks) != 1 || detail.Subtasks[0].Done {
		t.Fatalf("expected 1 unchecked copied subtask, got %+v", detail.Subtasks)
	}
}

func TestWontDoTerminalLifecycleQueriesCountsAndArchiveOrder(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, ListInput{Name: "工作", Color: "#6366f1"})
	if err != nil {
		t.Fatalf("CreateList failed: %v", err)
	}
	tagUrgent, err := st.CreateTag(ctx, TagInput{Name: "紧急"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	todayDue := domain.EndOfDayMs(now.UnixMilli(), "UTC", 0)
	ruleStr, err := (&domain.Recurrence{Freq: domain.FreqWeekly, Interval: 1}).Encode()
	if err != nil {
		t.Fatalf("Encode recurrence failed: %v", err)
	}

	tTodo, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:    "收集箱待办",
		Priority: domain.PriorityLow,
		DueAtMs:  &todayDue,
		TagIDs:   []string{tagUrgent.ID},
	})
	if err != nil {
		t.Fatalf("create todo task failed: %v", err)
	}
	tWont, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		ListID:         &workList.ID,
		Title:          "工作周例会",
		Priority:       domain.PriorityHigh,
		DueAtMs:        &todayDue,
		DueTZ:          "UTC",
		RecurrenceRule: ruleStr,
		TagIDs:         []string{tagUrgent.ID},
	})
	if err != nil {
		t.Fatalf("create wont_do candidate failed: %v", err)
	}
	tDone, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:   "已完成项",
		DueAtMs: &todayDue,
	})
	if err != nil {
		t.Fatalf("create done candidate failed: %v", err)
	}
	if _, err := st.ToggleTaskComplete(ctx, tDone.ID, "UTC"); err != nil {
		t.Fatalf("complete done candidate failed: %v", err)
	}

	wontStatus := domain.StatusWontDo
	updated, err := st.UpdateTask(ctx, tWont.ID, TaskUpdateInput{Status: &wontStatus})
	if err != nil {
		t.Fatalf("UpdateTask wont_do failed: %v", err)
	}
	if updated.Status != domain.StatusWontDo || updated.CompletedAtMs == nil {
		t.Fatalf("expected status=wont_do with non-nil CompletedAtMs, got status=%q completedAtMs=%v", updated.Status, updated.CompletedAtMs)
	}
	origArchivedAt := *updated.CompletedAtMs

	// Subsequent note edit preserves original archive timestamp and triggers outbox write.
	note := "改期取消"
	reEdited, err := st.UpdateTask(ctx, tWont.ID, TaskUpdateInput{Notes: &note})
	if err != nil {
		t.Fatalf("UpdateTask notes on wont_do failed: %v", err)
	}
	if reEdited.CompletedAtMs == nil || *reEdited.CompletedAtMs != origArchivedAt {
		t.Fatalf("archive timestamp drifted on edit: got %v, want %d", reEdited.CompletedAtMs, origArchivedAt)
	}

	// Marking recurring task wont_do must not spawn a next occurrence (still 3 tasks total).
	allWithClosed, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, IncludeCompleted: true, NowMs: now.UnixMilli(), Timezone: "UTC"})
	if err != nil || len(allWithClosed) != 3 {
		t.Fatalf("allWithClosed = %d (err=%v), want 3 (no spawned recurrence)", len(allWithClosed), err)
	}
	// With IncludeCompleted=true, active todo sorts ahead of both done and wont_do even with lower priority.
	if allWithClosed[0].ID != tTodo.ID {
		t.Fatalf("expected active todo (%s) sorted ahead of done/wont_do, got first=%s (status=%s)", tTodo.ID, allWithClosed[0].ID, allWithClosed[0].Status)
	}

	// Active smart views, list/tag views, and default search must exclude wont_do.
	for _, tc := range []struct {
		name   string
		filter TaskFilter
		want   int
	}{
		{"today", TaskFilter{View: domain.ViewToday, NowMs: now.UnixMilli(), Timezone: "UTC"}, 1},
		{"next7", TaskFilter{View: domain.ViewNext7Days, NowMs: now.UnixMilli(), Timezone: "UTC"}, 1},
		{"inbox", TaskFilter{View: domain.ViewInbox, NowMs: now.UnixMilli(), Timezone: "UTC"}, 1},
		{"all", TaskFilter{View: domain.ViewAll, NowMs: now.UnixMilli(), Timezone: "UTC"}, 1},
		{"workList", TaskFilter{View: domain.ViewList, ListID: workList.ID, NowMs: now.UnixMilli(), Timezone: "UTC"}, 0},
		{"urgentTag", TaskFilter{View: domain.ViewTag, TagID: tagUrgent.ID, NowMs: now.UnixMilli(), Timezone: "UTC"}, 1},
		{"defaultSearch", TaskFilter{View: domain.ViewAll, SearchQuery: "工作周例会", NowMs: now.UnixMilli(), Timezone: "UTC"}, 0},
		{"completedView", TaskFilter{View: domain.ViewCompleted, NowMs: now.UnixMilli(), Timezone: "UTC"}, 2},
	} {
		got, qErr := st.QueryTasks(ctx, tc.filter)
		if qErr != nil || len(got) != tc.want {
			t.Fatalf("QueryTasks(%s) = %d (err=%v), want %d", tc.name, len(got), qErr, tc.want)
		}
	}

	// SidebarCounts excludes wont_do from active badges and includes it in Completed.
	counts, err := st.SidebarCounts(ctx, now.UnixMilli(), "UTC")
	if err != nil {
		t.Fatalf("SidebarCounts failed: %v", err)
	}
	if counts.Inbox != 1 || counts.Today != 1 || counts.Next7Days != 1 || counts.All != 1 || counts.Completed != 2 || counts.ByList[workList.ID] != 0 || counts.ByTag[tagUrgent.ID] != 1 {
		t.Fatalf("unexpected SidebarCounts with wont_do: %+v", counts)
	}

	// Review completion stats must count ONLY done tasks (excluding wont_do).
	doneSince, err := st.ListCompletedTasksSince(ctx, now.AddDate(0, 0, -7).UnixMilli(), 50)
	if err != nil || len(doneSince) != 1 || doneSince[0].ID != tDone.ID {
		t.Fatalf("ListCompletedTasksSince = (%+v, %v), want only [%s]", doneSince, err, tDone.ID)
	}

	// Outbox records status update atomically.
	outbox, err := st.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox failed: %v", err)
	}
	foundOutbox := false
	for _, entry := range outbox {
		if entry.EntityID == tWont.ID {
			foundOutbox = true
			break
		}
	}
	if !foundOutbox {
		t.Fatalf("expected sync_outbox entry for wont_do task %s", tWont.ID)
	}

	// Restoring wont_do back to todo clears CompletedAtMs and returns task to active views/counts.
	todoStatus := domain.StatusTodo
	restored, err := st.UpdateTask(ctx, tWont.ID, TaskUpdateInput{Status: &todoStatus})
	if err != nil {
		t.Fatalf("restore todo failed: %v", err)
	}
	if restored.Status != domain.StatusTodo || restored.CompletedAtMs != nil {
		t.Fatalf("restored task = (%q, %v), want todo with nil CompletedAtMs", restored.Status, restored.CompletedAtMs)
	}
	countsAfter, err := st.SidebarCounts(ctx, now.UnixMilli(), "UTC")
	if err != nil {
		t.Fatalf("SidebarCounts after restore failed: %v", err)
	}
	if countsAfter.All != 2 || countsAfter.Completed != 1 || countsAfter.ByList[workList.ID] != 1 {
		t.Fatalf("unexpected SidebarCounts after restore: %+v", countsAfter)
	}
}

func TestQueryTasksSearchAccuracy(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	create := func(title, notes string) string {
		t.Helper()
		task, cErr := st.CreateTaskWithInput(ctx, TaskCreateInput{
			Title: title,
			Notes: notes,
		})
		if cErr != nil {
			t.Fatalf("create %q failed: %v", title, cErr)
		}
		return task.ID
	}

	tMixDirect := create("修复后端 API 限流", "紧急排查")
	tMixCross := create("修复登录问题", "后端 API 返回 500")
	tAPIOnly := create("Write API docs", "REST endpoints")
	tFixUIOnly := create("修复 UI 样式", "移动端按钮对齐")
	tCpp := create("Prepare C++ benchmark report", "Include latency P99 numbers")
	tCallDentist := create("Call dentist", "Confirm P99 insurance code")
	tCLang := create("C language notes", "pointers and structs")
	tUnderscore := create("Fix foo_bar parser", "edge case")
	tSpacedFoo := create("Fix foo bar parser", "fooXbar variant")
	tWildcard := create("Reach 100% test pass", `path C:\work\v1.2 and 项目-1`)
	tWildcardDistractor := create("Reach 1000 items", "项目 2 v1X2")
	tMilk := create("去超市买牛奶", "全脂与燕麦")
	tMilkPartial := create("去超市买面包", "")
	tCafe := create("Visit café downtown", "NOT urgent OR deferred AND calm")

	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "mixed_cjk_ascii", query: "修复 API", want: []string{tMixDirect, tMixCross}},
		{name: "mixed_cjk_ascii_lowercase", query: "修复 api", want: []string{tMixDirect, tMixCross}},
		{name: "mixed_cjk_ascii_fullwidth_space", query: "修复\u3000API", want: []string{tMixDirect, tMixCross}},
		{name: "mixed_cjk_ascii_no_false_positive_api_only", query: "修复 API 限流", want: []string{tMixDirect}},
		{name: "punctuation_cpp_no_c_prefix_leak", query: "C++", want: []string{tCpp}},
		{name: "punctuation_cpp_case_insensitive", query: "c++", want: []string{tCpp}},
		{name: "punctuation_and_notes_cross_column", query: "C++ P99", want: []string{tCpp}},
		{name: "underscore_literal_no_space_or_wildcard_leak", query: "foo_bar", want: []string{tUnderscore}},
		{name: "like_percent_literal", query: "100%", want: []string{tWildcard}},
		{name: "like_backslash_and_dot_literal", query: `C:\work\v1.2`, want: []string{tWildcard}},
		{name: "dot_version_literal", query: "v1.2", want: []string{tWildcard}},
		{name: "hyphen_cjk_literal", query: "项目-1", want: []string{tWildcard}},
		{name: "cjk_multi_token_non_adjacent", query: "去超市 牛奶", want: []string{tMilk}},
		{name: "cjk_single_token", query: "牛奶", want: []string{tMilk}},
		{name: "ascii_multi_token_cross_column", query: "bench P99", want: []string{tCpp}},
		{name: "ascii_midword_multi_token_cross_column", query: "mark P99", want: []string{tCpp}},
		{name: "ascii_fts_diacritic_folding", query: "cafe", want: []string{tCafe}},
		{name: "fts_reserved_keywords_quoted", query: "NOT OR AND", want: []string{tCafe}},
	}

	// Ensure distractors exist and are referenced so compiler/lint stay happy.
	_ = tAPIOnly
	_ = tFixUIOnly
	_ = tCallDentist
	_ = tCLang
	_ = tSpacedFoo
	_ = tWildcardDistractor
	_ = tMilkPartial

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, qErr := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: tc.query})
			if qErr != nil {
				t.Fatalf("QueryTasks(%q) failed: %v", tc.query, qErr)
			}
			gotSet := make(map[string]bool, len(got))
			gotTitles := make([]string, 0, len(got))
			for _, item := range got {
				gotSet[item.ID] = true
				gotTitles = append(gotTitles, item.Title)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("QueryTasks(%q) returned %d tasks %v, want %d", tc.query, len(got), gotTitles, len(tc.want))
			}
			for _, id := range tc.want {
				if !gotSet[id] {
					t.Fatalf("QueryTasks(%q) missing expected task %s; got %v", tc.query, id, gotTitles)
				}
			}
		})
	}

	// Whitespace-only query behaves like empty search (returns all 14 tasks).
	allRes, err := st.QueryTasks(ctx, TaskFilter{View: domain.ViewAll, SearchQuery: "   \t\u3000  "})
	if err != nil || len(allRes) != 14 {
		t.Fatalf("whitespace-only search returned %d tasks (err=%v), want 14", len(allRes), err)
	}
}

func TestDeleteTaskCascadesSubtasksAndTagsToOutboxAndSync(t *testing.T) {
	ctx := context.Background()
	stA, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open stA failed: %v", err)
	}
	defer stA.Close()

	stB, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open stB failed: %v", err)
	}
	defer stB.Close()

	tagKeep, err := stA.CreateTag(ctx, TagInput{Name: "Backend"})
	if err != nil {
		t.Fatalf("CreateTag keep failed: %v", err)
	}
	tagOld, err := stA.CreateTag(ctx, TagInput{Name: "Old"})
	if err != nil {
		t.Fatalf("CreateTag old failed: %v", err)
	}
	task, err := stA.CreateTaskWithInput(ctx, TaskCreateInput{
		Title:  "Ship cascade fix",
		TagIDs: []string{tagKeep.ID, tagOld.ID},
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}
	// Remove tagOld beforehand so its task_tag row is already soft-deleted.
	if err := stA.SetTaskTags(ctx, task.ID, []string{tagKeep.ID}); err != nil {
		t.Fatalf("SetTaskTags failed: %v", err)
	}
	subActive, err := stA.CreateSubtask(ctx, task.ID, "Active child")
	if err != nil {
		t.Fatalf("CreateSubtask active failed: %v", err)
	}
	subAlreadyDel, err := stA.CreateSubtask(ctx, task.ID, "Deleted child")
	if err != nil {
		t.Fatalf("CreateSubtask alreadyDel failed: %v", err)
	}
	if err := stA.DeleteSubtask(ctx, subAlreadyDel.ID); err != nil {
		t.Fatalf("DeleteSubtask failed: %v", err)
	}

	// Sync initial state to peer stB and ack outbox on stA so only DeleteTask records appear next.
	initChanges, err := stA.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox init failed: %v", err)
	}
	if _, err := stB.ApplyRemoteChanges(ctx, initChanges, 1, time.Now().UnixMilli(), false); err != nil {
		t.Fatalf("ApplyRemoteChanges init failed: %v", err)
	}
	acks := make([]OutboxAck, 0, len(initChanges))
	for _, c := range initChanges {
		acks = append(acks, OutboxAck{EntityType: c.EntityType, EntityID: c.EntityID, UpdatedAtMs: c.UpdatedAtMs})
	}
	if err := stA.AckOutbox(ctx, acks); err != nil {
		t.Fatalf("AckOutbox init failed: %v", err)
	}

	// Record already-deleted subtask timestamp to verify DeleteTask does not re-tombstone it.
	rowsBefore, err := stA.db.Query(ctx, `SELECT updated_at_ms FROM subtasks WHERE id = ?`, subAlreadyDel.ID)
	if err != nil || len(rowsBefore.Values) != 1 {
		t.Fatalf("query subAlreadyDel before failed: %v", err)
	}
	alreadyDelUpdated := asInt64(rowsBefore.Values[0][0])

	if err := stA.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("DeleteTask failed: %v", err)
	}

	// Active child rows in subtasks and task_tags must be soft-deleted in SQLite.
	subRows, err := stA.db.Query(ctx, `SELECT COUNT(*) FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL`, task.ID)
	if err != nil || asInt64(subRows.Values[0][0]) != 0 {
		t.Fatalf("active subtasks after DeleteTask = %v (err=%v), want 0", subRows.Values, err)
	}
	tagRows, err := stA.db.Query(ctx, `SELECT COUNT(*) FROM task_tags WHERE task_id = ? AND deleted_at_ms IS NULL`, task.ID)
	if err != nil || asInt64(tagRows.Values[0][0]) != 0 {
		t.Fatalf("active task_tags after DeleteTask = %v (err=%v), want 0", tagRows.Values, err)
	}
	// Already-deleted subtask timestamp must remain unchanged.
	rowsAfter, err := stA.db.Query(ctx, `SELECT updated_at_ms FROM subtasks WHERE id = ?`, subAlreadyDel.ID)
	if err != nil || asInt64(rowsAfter.Values[0][0]) != alreadyDelUpdated {
		t.Fatalf("already-deleted subtask updated_at_ms changed: got %v, want %d", rowsAfter.Values, alreadyDelUpdated)
	}

	// Outbox must contain tombstones for task, active subtask, and active task_tag ONLY (not already-deleted ones).
	delChanges, err := stA.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox after DeleteTask failed: %v", err)
	}
	seen := make(map[string]bool, len(delChanges))
	for _, c := range delChanges {
		if c.DeletedAtMs == nil {
			t.Fatalf("expected tombstone for %s:%s, got nil DeletedAtMs", c.EntityType, c.EntityID)
		}
		seen[string(c.EntityType)+":"+c.EntityID] = true
	}
	wantKeys := []string{
		string(syncproto.EntityTask) + ":" + task.ID,
		string(syncproto.EntitySubtask) + ":" + subActive.ID,
		string(syncproto.EntityTaskTag) + ":" + taskTagKey(task.ID, tagKeep.ID),
	}
	if len(delChanges) != len(wantKeys) {
		t.Fatalf("outbox tombstone count = %d (%v), want %d (%v)", len(delChanges), seen, len(wantKeys), wantKeys)
	}
	for _, k := range wantKeys {
		if !seen[k] {
			t.Fatalf("missing expected tombstone %s in outbox %v", k, seen)
		}
	}

	// Propagating those tombstones to peer stB must also soft-delete task, subtask, and task_tag.
	if _, err := stB.ApplyRemoteChanges(ctx, delChanges, 2, time.Now().UnixMilli(), false); err != nil {
		t.Fatalf("ApplyRemoteChanges delete failed: %v", err)
	}
	peerSubs, err := stB.db.Query(ctx, `SELECT COUNT(*) FROM subtasks WHERE task_id = ? AND deleted_at_ms IS NULL`, task.ID)
	if err != nil || asInt64(peerSubs.Values[0][0]) != 0 {
		t.Fatalf("peer active subtasks after sync = %v (err=%v), want 0", peerSubs.Values, err)
	}
	peerTags, err := stB.db.Query(ctx, `SELECT COUNT(*) FROM task_tags WHERE task_id = ? AND deleted_at_ms IS NULL`, task.ID)
	if err != nil || asInt64(peerTags.Values[0][0]) != 0 {
		t.Fatalf("peer active task_tags after sync = %v (err=%v), want 0", peerTags.Values, err)
	}
}

func TestSubtaskOperationsRejectSoftDeletedParentTask(t *testing.T) {
	ctx := context.Background()

	runScenario := func(t *testing.T, remoteOnlyParentDelete bool) {
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer st.Close()

		task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Parent task"})
		if err != nil {
			t.Fatalf("CreateTaskWithInput failed: %v", err)
		}
		sub, err := st.CreateSubtask(ctx, task.ID, "Child item")
		if err != nil {
			t.Fatalf("CreateSubtask failed: %v", err)
		}

		if remoteOnlyParentDelete {
			// Simulate an older client sending only a task tombstone without subtask tombstones.
			delMs := task.UpdatedAtMs + 100
			tomb := task
			tomb.UpdatedAtMs = delMs
			tomb.UpdatedByDevice = "legacy-peer"
			tomb.DeletedAtMs = &delMs
			payload, _ := json.Marshal(tomb)
			if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{{
				EntityType:      syncproto.EntityTask,
				EntityID:        task.ID,
				UpdatedAtMs:     delMs,
				UpdatedByDevice: "legacy-peer",
				DeletedAtMs:     &delMs,
				Payload:         payload,
			}}, 1, delMs, false); err != nil {
				t.Fatalf("ApplyRemoteChanges task tombstone failed: %v", err)
			}
		} else {
			if err := st.DeleteTask(ctx, task.ID); err != nil {
				t.Fatalf("DeleteTask failed: %v", err)
			}
		}

		subs, err := st.ListSubtasks(ctx, task.ID)
		if err != nil {
			t.Fatalf("ListSubtasks failed: %v", err)
		}
		if len(subs) != 0 {
			t.Fatalf("ListSubtasks on deleted parent returned %d items, want 0", len(subs))
		}
		if _, err := st.ToggleSubtask(ctx, sub.ID); err == nil {
			t.Fatalf("ToggleSubtask on deleted parent succeeded, want error")
		}
		if _, err := st.UpdateSubtaskTitle(ctx, sub.ID, "Renamed"); err == nil {
			t.Fatalf("UpdateSubtaskTitle on deleted parent succeeded, want error")
		}
		if err := st.DeleteSubtask(ctx, sub.ID); err == nil {
			t.Fatalf("DeleteSubtask on deleted parent succeeded, want error")
		}
		doneTrue := true
		if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "toggle orphan subtask",
			Ops: []ActionOp{
				{Op: OpSetSubtaskDone, SubtaskID: sub.ID, Done: &doneTrue},
			},
		}); err == nil {
			t.Fatalf("ApplyActionBatch(OpSetSubtaskDone) on deleted parent succeeded, want error")
		}
	}

	t.Run("local_delete_task", func(t *testing.T) { runScenario(t, false) })
	t.Run("remote_task_only_tombstone", func(t *testing.T) { runScenario(t, true) })
}

func TestUndoActionBatchDetectsDeletedParentForSubtaskOps(t *testing.T) {
	ctx := context.Background()

	runScenario := func(t *testing.T, remoteOnlyParentDelete bool) {
		st, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open failed: %v", err)
		}
		defer st.Close()

		task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{Title: "Batch target"})
		if err != nil {
			t.Fatalf("CreateTaskWithInput failed: %v", err)
		}
		existingSub, err := st.CreateSubtask(ctx, task.ID, "Pre-existing step")
		if err != nil {
			t.Fatalf("CreateSubtask failed: %v", err)
		}

		doneTrue := true
		batch, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "ai",
			Summary: "update and add subtasks",
			Ops: []ActionOp{
				{Op: OpSetSubtaskDone, SubtaskID: existingSub.ID, Done: &doneTrue},
				{Op: OpAddSubtasks, TaskID: task.ID, Titles: []string{"Added step"}},
			},
		})
		if err != nil {
			t.Fatalf("ApplyActionBatch failed: %v", err)
		}

		if remoteOnlyParentDelete {
			delMs := task.UpdatedAtMs + 500
			tomb := task
			tomb.UpdatedAtMs = delMs
			tomb.UpdatedByDevice = "legacy-peer"
			tomb.DeletedAtMs = &delMs
			payload, _ := json.Marshal(tomb)
			if _, err := st.ApplyRemoteChanges(ctx, []syncproto.ChangeRecord{{
				EntityType:      syncproto.EntityTask,
				EntityID:        task.ID,
				UpdatedAtMs:     delMs,
				UpdatedByDevice: "legacy-peer",
				DeletedAtMs:     &delMs,
				Payload:         payload,
			}}, 1, delMs, false); err != nil {
				t.Fatalf("ApplyRemoteChanges failed: %v", err)
			}
		} else {
			if err := st.DeleteTask(ctx, task.ID); err != nil {
				t.Fatalf("DeleteTask failed: %v", err)
			}
		}

		// Clear outbox before undo so we can assert force=true does not emit orphan subtask updates.
		prevOutbox, err := st.ReadOutbox(ctx, 100)
		if err != nil {
			t.Fatalf("ReadOutbox failed: %v", err)
		}
		acks := make([]OutboxAck, 0, len(prevOutbox))
		for _, c := range prevOutbox {
			acks = append(acks, OutboxAck{EntityType: c.EntityType, EntityID: c.EntityID, UpdatedAtMs: c.UpdatedAtMs})
		}
		if err := st.AckOutbox(ctx, acks); err != nil {
			t.Fatalf("AckOutbox failed: %v", err)
		}

		_, err = st.UndoActionBatch(ctx, batch.BatchID, false)
		var conflictErr *UndoConflictError
		if !errors.As(err, &conflictErr) {
			t.Fatalf("UndoActionBatch(force=false) err = %v, want *UndoConflictError", err)
		}
		if len(conflictErr.Conflicts) != 2 {
			t.Fatalf("conflict count = %d (%+v), want 2", len(conflictErr.Conflicts), conflictErr.Conflicts)
		}
		wantReasons := map[string]bool{
			"subtask deleted after batch":         false,
			"created subtask deleted after batch": false,
		}
		for _, c := range conflictErr.Conflicts {
			if _, ok := wantReasons[c.Reason]; !ok {
				t.Fatalf("unexpected unmapped conflict reason %q (conflicts=%+v)", c.Reason, conflictErr.Conflicts)
			}
			wantReasons[c.Reason] = true
		}
		for reason, found := range wantReasons {
			if !found {
				t.Fatalf("missing expected conflict reason %q in %+v", reason, conflictErr.Conflicts)
			}
		}

		// force=true must skip orphaned subtasks and emit zero subtask outbox writes.
		undoRes, err := st.UndoActionBatch(ctx, batch.BatchID, true)
		if err != nil {
			t.Fatalf("UndoActionBatch(force=true) failed: %v", err)
		}
		if len(undoRes.RestoredSubtasks) != 0 || len(undoRes.DeletedSubtasks) != 0 {
			t.Fatalf("force undo mutated orphaned subtasks: %+v", undoRes)
		}
		outboxAfter, err := st.ReadOutbox(ctx, 100)
		if err != nil {
			t.Fatalf("ReadOutbox after force undo failed: %v", err)
		}
		if len(outboxAfter) != 0 {
			t.Fatalf("expected 0 outbox entries after force undo on deleted parent, got %+v", outboxAfter)
		}
	}

	t.Run("local_delete_task", func(t *testing.T) { runScenario(t, false) })
	t.Run("remote_task_only_tombstone", func(t *testing.T) { runScenario(t, true) })
}

func TestDeleteTaskPreventsZombieResurrectionOnBackupImport(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	tag, err := st.CreateTag(ctx, TagInput{Name: "Release"})
	if err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	task, err := st.CreateTaskWithInput(ctx, TaskCreateInput{
		Title: "Prepare release notes",
	})
	if err != nil {
		t.Fatalf("CreateTaskWithInput failed: %v", err)
	}

	// Backup 1: taken when task had NO subtasks and NO tags.
	snapBare, err := st.ExportSnapshot(ctx, "test")
	if err != nil {
		t.Fatalf("ExportSnapshot bare failed: %v", err)
	}

	// Later user adds a subtask and tag, then takes Backup 2.
	sub, err := st.CreateSubtask(ctx, task.ID, "Draft changelog")
	if err != nil {
		t.Fatalf("CreateSubtask failed: %v", err)
	}
	if err := st.SetTaskTags(ctx, task.ID, []string{tag.ID}); err != nil {
		t.Fatalf("SetTaskTags failed: %v", err)
	}
	snapFull, err := st.ExportSnapshot(ctx, "test")
	if err != nil {
		t.Fatalf("ExportSnapshot full failed: %v", err)
	}

	// User deletes the task.
	if err := st.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("DeleteTask failed: %v", err)
	}

	// Scenario A: Importing Backup 1 (bare task) must NOT resurrect deleted subtask or tag.
	if _, err := st.ImportSnapshot(ctx, []byte(snapBare.JSON), ImportConflictSkip); err != nil {
		t.Fatalf("ImportSnapshot bare failed: %v", err)
	}
	detailBare, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail after bare import failed: %v", err)
	}
	if len(detailBare.Subtasks) != 0 {
		t.Fatalf("bare backup resurrected %d zombie subtasks: %+v", len(detailBare.Subtasks), detailBare.Subtasks)
	}
	if len(detailBare.TagIDs) != 0 {
		t.Fatalf("bare backup resurrected zombie tags: %v", detailBare.TagIDs)
	}

	// Delete again, clear outbox, then Scenario B: Importing Backup 2 in default skip mode
	// must revive both subtask and tag and enqueue them to sync_outbox.
	if err := st.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("second DeleteTask failed: %v", err)
	}
	ob, err := st.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox before full import failed: %v", err)
	}
	acks := make([]OutboxAck, 0, len(ob))
	for _, c := range ob {
		acks = append(acks, OutboxAck{EntityType: c.EntityType, EntityID: c.EntityID, UpdatedAtMs: c.UpdatedAtMs})
	}
	if err := st.AckOutbox(ctx, acks); err != nil {
		t.Fatalf("AckOutbox failed: %v", err)
	}

	impFull, err := st.ImportSnapshot(ctx, []byte(snapFull.JSON), ImportConflictSkip)
	if err != nil {
		t.Fatalf("ImportSnapshot full failed: %v", err)
	}
	if impFull.SubtasksImported != 1 || impFull.TaskTagsImported != 1 {
		t.Fatalf("full skip import result = %+v, want SubtasksImported=1 TaskTagsImported=1", impFull)
	}
	detailFull, err := st.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatalf("GetTaskDetail after full import failed: %v", err)
	}
	if len(detailFull.Subtasks) != 1 || detailFull.Subtasks[0].ID != sub.ID {
		t.Fatalf("full import subtasks = %+v, want [%s]", detailFull.Subtasks, sub.ID)
	}
	if len(detailFull.TagIDs) != 1 || detailFull.TagIDs[0] != tag.ID {
		t.Fatalf("full import tagIds = %v, want [%s]", detailFull.TagIDs, tag.ID)
	}
	obAfter, err := st.ReadOutbox(ctx, 100)
	if err != nil {
		t.Fatalf("ReadOutbox after full import failed: %v", err)
	}
	seenRevived := make(map[string]bool, len(obAfter))
	for _, c := range obAfter {
		if c.DeletedAtMs == nil {
			seenRevived[string(c.EntityType)+":"+c.EntityID] = true
		}
	}
	if !seenRevived[string(syncproto.EntitySubtask)+":"+sub.ID] || !seenRevived[string(syncproto.EntityTaskTag)+":"+taskTagKey(task.ID, tag.ID)] {
		t.Fatalf("revived subtask/task_tag missing from sync_outbox: %v", seenRevived)
	}
}

func TestListCompletedTasksInListSinceFiltersBeforeLimit(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer st.Close()

	workList, err := st.CreateList(ctx, ListInput{Name: "Work"})
	if err != nil {
		t.Fatal(err)
	}
	personalList, err := st.CreateList(ctx, ListInput{Name: "Personal"})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	earlier := now.Add(-48 * time.Hour).UnixMilli()
	later := now.Add(-1 * time.Hour).UnixMilli()

	// Create 2 earlier completed tasks in Work and 5 newer completed tasks in Personal.
	workDone := domain.StatusDone
	for i := 0; i < 2; i++ {
		ts := earlier + int64(i*1000)
		title := "Work done " + string(rune('A'+i))
		if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "seed work done",
			Ops: []ActionOp{{
				Op:            OpCreateTask,
				Title:         &title,
				ListID:        &workList.ID,
				Status:        &workDone,
				CompletedAtMs: &ts,
			}},
		}); err != nil {
			t.Fatalf("seed work done %d failed: %v", i, err)
		}
	}
	for i := 0; i < 5; i++ {
		ts := later + int64(i*1000)
		title := "Personal done " + string(rune('A'+i))
		if _, err := st.ApplyActionBatch(ctx, ActionBatchInput{
			Source:  "cli",
			Summary: "seed personal done",
			Ops: []ActionOp{{
				Op:            OpCreateTask,
				Title:         &title,
				ListID:        &personalList.ID,
				Status:        &workDone,
				CompletedAtMs: &ts,
			}},
		}); err != nil {
			t.Fatalf("seed personal done %d failed: %v", i, err)
		}
	}

	// With limit=2, SQL must filter by workList.ID BEFORE applying LIMIT so both older Work tasks are returned.
	gotWork, err := st.ListCompletedTasksInListSince(ctx, now.Add(-72*time.Hour).UnixMilli(), workList.ID, 2)
	if err != nil {
		t.Fatalf("ListCompletedTasksInListSince(work) failed: %v", err)
	}
	if len(gotWork) != 2 {
		t.Fatalf("ListCompletedTasksInListSince(work, limit=2) len = %d, want 2", len(gotWork))
	}
	for _, item := range gotWork {
		if item.ListID == nil || *item.ListID != workList.ID {
			t.Fatalf("unexpected non-work task returned: %+v", item)
		}
	}

	// Unknown list ID safely returns empty slice.
	gotUnknown, err := st.ListCompletedTasksInListSince(ctx, now.Add(-72*time.Hour).UnixMilli(), "missing-list-id", 10)
	if err != nil || len(gotUnknown) != 0 {
		t.Fatalf("ListCompletedTasksInListSince(unknown) = (%+v, %v), want empty", gotUnknown, err)
	}

	// Soft-deleted list ID also returns empty slice.
	if err := st.DeleteList(ctx, workList.ID); err != nil {
		t.Fatal(err)
	}
	gotDeleted, err := st.ListCompletedTasksInListSince(ctx, now.Add(-72*time.Hour).UnixMilli(), workList.ID, 10)
	if err != nil || len(gotDeleted) != 0 {
		t.Fatalf("ListCompletedTasksInListSince(deleted) = (%+v, %v), want empty", gotDeleted, err)
	}
}
