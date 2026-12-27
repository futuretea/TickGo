package domain

import (
	"slices"
	"testing"
	"time"
)

func TestParseQuickAddTokens(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC).UnixMilli()
	ptr := func(v int64) *int64 { return &v }

	cases := []struct {
		name         string
		raw          string
		wantTitle    string
		wantPriority Priority
		wantDueAtMs  *int64
		wantAllDay   bool
		wantTags     []string
	}{
		{
			name:         "chinese_tokens_full",
			raw:          "提交季度报告 !高 #工作 #复盘 明天",
			wantTitle:    "提交季度报告",
			wantPriority: PriorityHigh,
			wantDueAtMs:  ptr(EndOfDayMs(now, "UTC", 1)),
			wantAllDay:   true,
			wantTags:     []string{"工作", "复盘"},
		},
		{
			name:         "english_and_numeric_priority_and_dates",
			raw:          "Ship release !2 #Backend nextweek",
			wantTitle:    "Ship release",
			wantPriority: PriorityMedium,
			wantDueAtMs:  ptr(EndOfDayMs(now, "UTC", 7)),
			wantAllDay:   true,
			wantTags:     []string{"Backend"},
		},
		{
			name:         "fullwidth_priority_and_today_and_day_after_tomorrow",
			raw:          "买菜 ！低 后天",
			wantTitle:    "买菜",
			wantPriority: PriorityLow,
			wantDueAtMs:  ptr(EndOfDayMs(now, "UTC", 2)),
			wantAllDay:   true,
		},
		{
			name:         "today_and_none_priority",
			raw:          "回顾日志 !0 today",
			wantTitle:    "回顾日志",
			wantPriority: PriorityNone,
			wantDueAtMs:  ptr(EndOfDayMs(now, "UTC", 0)),
			wantAllDay:   true,
		},
		{
			name:         "duplicate_and_case_insensitive_tags_stripped_from_title",
			raw:          "提交周报 #工作 #工作 #Work #work",
			wantTitle:    "提交周报",
			wantPriority: PriorityNone,
			wantTags:     []string{"工作", "Work"},
		},
		{
			name:         "plain_title_zero_tokens",
			raw:          "  整理桌面文件  ",
			wantTitle:    "整理桌面文件",
			wantPriority: PriorityNone,
		},
		{
			name:         "bare_hash_preserved_in_title",
			raw:          "C# # 练习",
			wantTitle:    "C# # 练习",
			wantPriority: PriorityNone,
		},
		{
			name:         "fallback_title_when_only_tokens",
			raw:          "!高 #urgent",
			wantTitle:    "!高 #urgent",
			wantPriority: PriorityHigh,
			wantTags:     []string{"urgent"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseQuickAdd(tc.raw, now, "UTC")
			if got.Title != tc.wantTitle {
				t.Errorf("Title = %q, want %q", got.Title, tc.wantTitle)
			}
			if got.Priority != tc.wantPriority {
				t.Errorf("Priority = %d, want %d", got.Priority, tc.wantPriority)
			}
			if got.DueAllDay != tc.wantAllDay {
				t.Errorf("DueAllDay = %v, want %v", got.DueAllDay, tc.wantAllDay)
			}
			switch {
			case tc.wantDueAtMs == nil && got.DueAtMs != nil:
				t.Errorf("DueAtMs = %d, want nil", *got.DueAtMs)
			case tc.wantDueAtMs != nil && got.DueAtMs == nil:
				t.Errorf("DueAtMs = nil, want %d", *tc.wantDueAtMs)
			case tc.wantDueAtMs != nil && *got.DueAtMs != *tc.wantDueAtMs:
				t.Errorf("DueAtMs = %d, want %d", *got.DueAtMs, *tc.wantDueAtMs)
			}
			if !slices.Equal(got.TagNames, tc.wantTags) {
				t.Errorf("TagNames = %v, want %v", got.TagNames, tc.wantTags)
			}
		})
	}
}
