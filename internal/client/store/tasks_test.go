package store

import (
	"context"
	"testing"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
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
