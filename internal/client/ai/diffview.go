package ai

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/client/store"
	"github.com/futuretea/tickgo/internal/domain"
)

type taskTimeBlockInfo struct {
	startAtMs   int64
	durationMin int
	dueTZ       string
}

type diffLookup struct {
	listNames      map[string]string
	taskTitles     map[string]string
	taskTimeBlocks map[string]taskTimeBlockInfo
	tagNames       map[string]string
	subtaskTitles  map[string]string
	refNames       map[string]string
	loc            *time.Location
	tzName         string
}

func buildProposalItems(
	ctx context.Context,
	st *store.Store,
	plan store.ActionBatchInput,
	preview store.BatchResult,
) []ProposalItemView {
	lookup := loadDiffLookup(ctx, st, plan.Timezone, hasSubtaskDoneOp(plan.Ops))
	items := make([]ProposalItemView, 0, len(plan.Ops))
	for i, op := range plan.Ops {
		var eff store.ActionEffect
		if i < len(preview.Effects) {
			eff = preview.Effects[i]
		}
		items = append(items, formatProposalItem(i, op, eff, lookup))
	}
	return items
}

func hasSubtaskDoneOp(ops []store.ActionOp) bool {
	for _, op := range ops {
		if op.Op == store.OpSetSubtaskDone {
			return true
		}
	}
	return false
}

func loadDiffLookup(ctx context.Context, st *store.Store, tzName string, loadSubtasks bool) *diffLookup {
	loc := time.Local
	trimmedTZ := strings.TrimSpace(tzName)
	if trimmedTZ != "" {
		if parsed, err := time.LoadLocation(trimmedTZ); err == nil {
			loc = parsed
		}
	}
	d := &diffLookup{
		listNames:      map[string]string{},
		taskTitles:     map[string]string{},
		taskTimeBlocks: map[string]taskTimeBlockInfo{},
		tagNames:       map[string]string{},
		subtaskTitles:  map[string]string{},
		refNames:       map[string]string{},
		loc:            loc,
		tzName:         trimmedTZ,
	}
	if lists, err := st.ListLists(ctx); err == nil {
		for _, l := range lists {
			d.listNames[l.ID] = l.Name
		}
	}
	if tasks, err := st.ListTasks(ctx); err == nil {
		for _, t := range tasks {
			d.taskTitles[t.ID] = t.Title
			if t.StartAtMs != nil && t.DurationMin > 0 {
				d.taskTimeBlocks[t.ID] = taskTimeBlockInfo{
					startAtMs:   *t.StartAtMs,
					durationMin: t.DurationMin,
					dueTZ:       t.DueTZ,
				}
			}
			if loadSubtasks {
				if subs, sErr := st.ListSubtasks(ctx, t.ID); sErr == nil {
					for _, sub := range subs {
						d.subtaskTitles[sub.ID] = sub.Title
					}
				}
			}
		}
	}
	if tags, err := st.ListTags(ctx); err == nil {
		for _, t := range tags {
			d.tagNames[t.ID] = t.Name
		}
	}
	return d
}

func formatProposalItem(idx int, op store.ActionOp, eff store.ActionEffect, d *diffLookup) ProposalItemView {
	switch op.Op {
	case store.OpCreateList:
		if ref := strings.TrimSpace(op.Ref); ref != "" {
			d.refNames[ref] = op.Name
		}
		details := []string{"创建自定义清单"}
		if c := strings.TrimSpace(op.Color); c != "" {
			details = append(details, "颜色: "+c)
		}
		return ProposalItemView{Index: idx, Op: op.Op, Badge: "新建清单", TargetTitle: op.Name, Details: details}
	case store.OpCreateTask:
		return formatCreateTaskItem(idx, op, d)
	case store.OpQuickAdd:
		return formatQuickAddItem(idx, op, d)
	case store.OpUpdateTask:
		return formatUpdateTaskItem(idx, op, eff, d)
	case store.OpCompleteTask:
		return formatCompleteTaskItem(idx, op, eff, d)
	case store.OpAddSubtasks:
		return formatAddSubtasksItem(idx, op, d)
	case store.OpSetSubtaskDone:
		return formatSetSubtaskDoneItem(idx, op, eff, d)
	default:
		return ProposalItemView{Index: idx, Op: op.Op, Badge: string(op.Op), TargetTitle: eff.TargetID, Details: []string{eff.Summary}}
	}
}

func formatQuickAddItem(idx int, op store.ActionOp, d *diffLookup) ProposalItemView {
	parsed := domain.ParseQuickAdd(op.RawText, time.Now().UnixMilli(), d.tzName)
	target := strings.TrimSpace(parsed.Title)
	if target == "" {
		target = strings.TrimSpace(op.RawText)
	}
	if ref := strings.TrimSpace(op.Ref); ref != "" {
		d.refNames[ref] = target
	}
	details := make([]string, 0, 5)
	if op.ListID != nil && strings.TrimSpace(*op.ListID) != "" {
		details = append(details, "清单: "+resolveDisplayName(*op.ListID, d.listNames, d.refNames))
	}
	if due := formatDueDetail(nil, parsed.DueAtMs, &parsed.DueAllDay, d.loc); due != "" {
		details = append(details, "截止: "+due)
	}
	if parsed.Priority != nil && *parsed.Priority != domain.PriorityNone {
		details = append(details, "优先级: "+priorityLabel(*parsed.Priority))
	}
	if tagLine := formatTagList(parsed.TagNames, nil, d.tagNames); tagLine != "" {
		details = append(details, "标签: "+tagLine)
	}
	if len(details) == 0 {
		details = append(details, "解析自快速输入")
	}
	return ProposalItemView{Index: idx, Op: op.Op, Badge: "快速新建", TargetTitle: target, Details: details}
}

func formatSetSubtaskDoneItem(idx int, op store.ActionOp, eff store.ActionEffect, d *diffLookup) ProposalItemView {
	target := resolveDisplayName(op.SubtaskID, d.subtaskTitles, d.refNames)
	state := "完成"
	if op.Done != nil && !*op.Done {
		state = "未完成"
	}
	details := []string{"设为" + state}
	if eff.Noop {
		details = []string{"已处于" + state + "状态（无需变更）"}
	}
	return ProposalItemView{Index: idx, Op: op.Op, Badge: "子任务状态", TargetTitle: target, Details: details}
}

func formatCreateTaskItem(idx int, op store.ActionOp, d *diffLookup) ProposalItemView {
	title := ""
	if op.Title != nil {
		title = strings.TrimSpace(*op.Title)
	}
	if ref := strings.TrimSpace(op.Ref); ref != "" {
		d.refNames[ref] = title
	}
	details := make([]string, 0, 7)
	if op.ListID != nil && strings.TrimSpace(*op.ListID) != "" {
		details = append(details, "清单: "+resolveDisplayName(*op.ListID, d.listNames, d.refNames))
	}
	if due := formatDueDetail(op.DueDate, op.DueAtMs, op.DueAllDay, d.loc); due != "" {
		details = append(details, "截止: "+due)
	}
	if op.Priority != nil && *op.Priority != domain.PriorityNone {
		details = append(details, "优先级: "+priorityLabel(*op.Priority))
	}
	if op.RecurrenceRule != nil && strings.TrimSpace(*op.RecurrenceRule) != "" {
		details = append(details, "重复: "+formatRecurrenceDetail(*op.RecurrenceRule))
	}
	if tagLine := formatTagList(op.TagNames, op.TagIDs, d.tagNames); tagLine != "" {
		details = append(details, "标签: "+tagLine)
	}
	if len(op.Subtasks) > 0 {
		details = append(details, "子任务: "+strings.Join(op.Subtasks, " / "))
	}
	if op.Notes != nil && strings.TrimSpace(*op.Notes) != "" {
		details = append(details, "备注: "+truncateSnippet(strings.TrimSpace(*op.Notes), 80))
	}
	return ProposalItemView{Index: idx, Op: op.Op, Badge: "新建任务", TargetTitle: title, Details: details}
}

func formatUpdateTaskItem(idx int, op store.ActionOp, eff store.ActionEffect, d *diffLookup) ProposalItemView {
	target := resolveDisplayName(op.TaskID, d.taskTitles, d.refNames)
	if target == "" {
		target = eff.TargetID
	}
	details := make([]string, 0, 8)
	warnings := make([]string, 0, 4)

	if op.Title != nil {
		details = append(details, "标题 → "+strings.TrimSpace(*op.Title))
	}
	details, warnings = appendUpdatePlacementAndSchedule(op, d, details, warnings)
	details, warnings = appendUpdateMetaAndTags(op, d, details, warnings)

	return ProposalItemView{
		Index:              idx,
		Op:                 op.Op,
		Badge:              "更新任务",
		TargetTitle:        target,
		Details:            details,
		HighImpactWarnings: warnings,
	}
}

func appendUpdatePlacementAndSchedule(
	op store.ActionOp,
	d *diffLookup,
	details, warnings []string,
) ([]string, []string) {
	if op.ClearList || (op.ListID != nil && strings.TrimSpace(*op.ListID) == "") {
		details = append(details, "清单 → 移回收集箱")
		warnings = append(warnings, "将把任务移出当前清单（移回收集箱）")
	} else if op.ListID != nil {
		details = append(details, "清单 → "+resolveDisplayName(*op.ListID, d.listNames, d.refNames))
	}
	if op.ClearDue {
		details = append(details, "清空截止日期")
		warnings = append(warnings, "将清空现有截止日期")
	} else if due := formatDueDetail(op.DueDate, op.DueAtMs, op.DueAllDay, d.loc); due != "" {
		details = append(details, "截止 → "+due)
	} else if op.DueAllDay != nil {
		if *op.DueAllDay {
			details = append(details, "截止类型 → 全天")
		} else {
			details = append(details, "截止类型 → 指定时刻")
		}
	}
	details, warnings = appendTimeBlockScheduleDiff(op, d, details, warnings)
	if op.RecurrenceRule != nil {
		rule := strings.TrimSpace(*op.RecurrenceRule)
		if rule == "" {
			details = append(details, "清空重复规则")
			warnings = append(warnings, "将清空任务现有重复规则")
		} else {
			details = append(details, "重复 → "+formatRecurrenceDetail(rule))
		}
	}
	return details, warnings
}

func appendUpdateMetaAndTags(
	op store.ActionOp,
	d *diffLookup,
	details, warnings []string,
) ([]string, []string) {
	if op.Priority != nil {
		details = append(details, "优先级 → "+priorityLabel(*op.Priority))
	}
	if op.Status != nil {
		if *op.Status == domain.StatusWontDo {
			details = append(details, "状态 → 不做了")
			warnings = append(warnings, "将标记任务为不做了")
		} else {
			details = append(details, "状态 → 待办")
		}
	}
	if op.ClearTags {
		details = append(details, "清空全部标签")
		warnings = append(warnings, "将清空任务现有全部标签")
	} else if tagLine := formatTagList(op.SetTagNames, op.SetTagIDs, d.tagNames); tagLine != "" {
		details = append(details, "标签 → "+tagLine)
	}
	if op.Notes != nil {
		trimmed := strings.TrimSpace(*op.Notes)
		if trimmed == "" {
			details = append(details, "清空备注")
			warnings = append(warnings, "将清空任务现有备注")
		} else {
			details = append(details, "覆盖备注: "+truncateSnippet(trimmed, 80))
			warnings = append(warnings, "将覆盖任务现有备注")
		}
	}
	return details, warnings
}

func appendTimeBlockScheduleDiff(
	op store.ActionOp,
	d *diffLookup,
	details, warnings []string,
) ([]string, []string) {
	tb, hasTB := d.taskTimeBlocks[strings.TrimSpace(op.TaskID)]
	if !hasTB {
		return details, warnings
	}
	rangeLabel := formatTimeBlockRange(tb, d.loc)
	if isDateOnlyTimeBlockShift(op) {
		details = append(details, fmt.Sprintf("时间块 → 保留时段 %s 并平移至新日期", rangeLabel))
		return details, warnings
	}
	if willUpdateClearTimeBlock(op) {
		details = append(details, fmt.Sprintf("清空时间块（原 %s）", rangeLabel))
		warnings = append(warnings, fmt.Sprintf("将清空任务现有日历时间块（%s）", rangeLabel))
	}
	return details, warnings
}

func isDateOnlyTimeBlockShift(op store.ActionOp) bool {
	if op.ClearDue || op.DueDate == nil || op.DueAllDay != nil {
		return false
	}
	return len(strings.TrimSpace(*op.DueDate)) == 10
}

func willUpdateClearTimeBlock(op store.ActionOp) bool {
	if op.ClearDue {
		return true
	}
	if op.DueAllDay != nil && *op.DueAllDay {
		return true
	}
	if op.DueAtMs != nil {
		return true
	}
	return op.DueDate != nil && !isDateOnlyTimeBlockShift(op)
}

func formatTimeBlockRange(tb taskTimeBlockInfo, fallbackLoc *time.Location) string {
	loc := fallbackLoc
	if tz := strings.TrimSpace(tb.dueTZ); tz != "" {
		if parsed, err := time.LoadLocation(tz); err == nil {
			loc = parsed
		}
	}
	start := time.UnixMilli(tb.startAtMs).In(loc)
	end := start.Add(time.Duration(tb.durationMin) * time.Minute)
	return fmt.Sprintf("%s–%s", start.Format("15:04"), end.Format("15:04"))
}

func formatRecurrenceDetail(raw string) string {
	trimmed := strings.TrimSpace(raw)
	r, err := domain.ParseRecurrence(trimmed)
	if err != nil || r == nil {
		return trimmed
	}
	unit := map[domain.RecurrenceFreq]string{
		domain.FreqDaily:   "天",
		domain.FreqWeekly:  "周",
		domain.FreqMonthly: "月",
		domain.FreqYearly:  "年",
	}[r.Freq]
	if unit == "" {
		return trimmed
	}
	base := "每" + unit
	if r.Interval > 1 {
		base = fmt.Sprintf("每 %d %s", r.Interval, unit)
	}
	if len(r.Weekdays) > 0 {
		names := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
		days := make([]string, 0, len(r.Weekdays))
		for _, wd := range r.Weekdays {
			if wd >= 0 && wd < len(names) {
				days = append(days, names[wd])
			}
		}
		if len(days) > 0 {
			base += "（" + strings.Join(days, "、") + "）"
		}
	}
	return base
}

func formatDueDetail(dueDate *string, dueAtMs *int64, dueAllDay *bool, loc *time.Location) string {
	if dueDate != nil && strings.TrimSpace(*dueDate) != "" {
		return strings.TrimSpace(*dueDate)
	}
	if dueAtMs == nil {
		return ""
	}
	t := time.UnixMilli(*dueAtMs).In(loc)
	if dueAllDay != nil && *dueAllDay {
		return t.Format("2006-01-02") + "（全天）"
	}
	return t.Format("2006-01-02 15:04")
}

func formatTagList(names, ids []string, tagNames map[string]string) string {
	parts := make([]string, 0, len(names)+len(ids))
	for _, n := range names {
		if t := strings.TrimSpace(n); t != "" {
			parts = append(parts, "#"+t)
		}
	}
	for _, id := range ids {
		if t := strings.TrimSpace(id); t != "" {
			if resolved, ok := tagNames[t]; ok && resolved != "" {
				parts = append(parts, "#"+resolved)
			} else {
				parts = append(parts, "#"+t)
			}
		}
	}
	return strings.Join(parts, " ")
}

func formatCompleteTaskItem(idx int, op store.ActionOp, eff store.ActionEffect, d *diffLookup) ProposalItemView {
	target := resolveDisplayName(op.TaskID, d.taskTitles, d.refNames)
	label := "标记完成"
	if op.Done != nil && !*op.Done {
		label = "重新打开为待办"
	}
	details := []string{label}
	if eff.SpawnedID != "" {
		details = append(details, "重复任务将自动生成下一期")
	}
	return ProposalItemView{Index: idx, Op: op.Op, Badge: "完成状态", TargetTitle: target, Details: details}
}

func formatAddSubtasksItem(idx int, op store.ActionOp, d *diffLookup) ProposalItemView {
	target := resolveDisplayName(op.TaskID, d.taskTitles, d.refNames)
	details := make([]string, 0, len(op.Titles))
	for _, t := range op.Titles {
		details = append(details, "+ "+strings.TrimSpace(t))
	}
	return ProposalItemView{Index: idx, Op: op.Op, Badge: "拆分子任务", TargetTitle: target, Details: details}
}

func resolveDisplayName(raw string, byID, byRef map[string]string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "@") {
		if name, ok := byRef[strings.TrimPrefix(s, "@")]; ok && name != "" {
			return name
		}
		return s
	}
	if name, ok := byID[s]; ok && name != "" {
		return name
	}
	return s
}

func priorityLabel(p domain.Priority) string {
	switch p {
	case domain.PriorityHigh:
		return "高 (Q1)"
	case domain.PriorityMedium:
		return "中 (Q2)"
	case domain.PriorityLow:
		return "低 (Q3)"
	default:
		return "无 (Q4)"
	}
}
