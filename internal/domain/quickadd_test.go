package domain

import (
	"testing"
	"time"
)

func TestParseQuickAddTokens(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC).UnixMilli()

	parsed := ParseQuickAdd("提交季度报告 !高 #工作 #复盘 明天", now, "UTC")
	if parsed.Title != "提交季度报告" {
		t.Errorf("Title = %q, want %q", parsed.Title, "提交季度报告")
	}
	if parsed.Priority != PriorityHigh {
		t.Errorf("Priority = %d, want %d", parsed.Priority, PriorityHigh)
	}
	if parsed.DueAtMs == nil || !parsed.DueAllDay {
		t.Fatalf("expected tomorrow due date, got %+v", parsed)
	}
	wantTomorrow := EndOfDayMs(now, "UTC", 1)
	if *parsed.DueAtMs != wantTomorrow {
		t.Errorf("DueAtMs = %d, want %d", *parsed.DueAtMs, wantTomorrow)
	}
	if len(parsed.TagNames) != 2 || parsed.TagNames[0] != "工作" || parsed.TagNames[1] != "复盘" {
		t.Errorf("TagNames = %v, want [工作 复盘]", parsed.TagNames)
	}

	// Fallback title when only tokens are provided
	onlyTokens := ParseQuickAdd("!高 #urgent", now, "UTC")
	if onlyTokens.Title != "!高 #urgent" {
		t.Errorf("fallback Title = %q, want original input", onlyTokens.Title)
	}
}
