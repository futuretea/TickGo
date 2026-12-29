package domain

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestNewIDFormatAndOrdering(t *testing.T) {
	uuidV7Re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	t1 := time.UnixMilli(1_766_000_000_000)
	t2 := time.UnixMilli(1_766_000_001_000)
	id1 := NewIDAt(t1)
	id2 := NewIDAt(t2)

	if !uuidV7Re.MatchString(id1) {
		t.Fatalf("id1 %q is not valid UUIDv7", id1)
	}
	if !uuidV7Re.MatchString(id2) {
		t.Fatalf("id2 %q is not valid UUIDv7", id2)
	}
	if id1 >= id2 {
		t.Fatalf("expected %q < %q for later timestamp", id1, id2)
	}
}

func TestQuadrantPriorityMapping(t *testing.T) {
	cases := []struct {
		priority Priority
		quadrant int
	}{
		{PriorityHigh, 1},
		{PriorityMedium, 2},
		{PriorityLow, 3},
		{PriorityNone, 4},
	}

	for _, tc := range cases {
		if !tc.priority.Valid() {
			t.Errorf("Priority(%d).Valid() = false, want true", tc.priority)
		}
		if got := tc.priority.Quadrant(); got != tc.quadrant {
			t.Errorf("Priority(%d).Quadrant() = %d, want %d", tc.priority, got, tc.quadrant)
		}
		gotP, err := PriorityFromQuadrant(tc.quadrant)
		if err != nil || gotP != tc.priority {
			t.Errorf("PriorityFromQuadrant(%d) = (%d, %v), want (%d, nil)", tc.quadrant, gotP, err, tc.priority)
		}
	}

	if Priority(-1).Valid() || Priority(4).Valid() {
		t.Error("expected out-of-range priorities to be invalid")
	}
	for _, bad := range []int{0, 5} {
		if _, err := PriorityFromQuadrant(bad); err == nil || !strings.Contains(err.Error(), "between 1 and 4") {
			t.Errorf("PriorityFromQuadrant(%d) err = %v, want range error", bad, err)
		}
	}
}

func TestCompareVersionAndMonotonicMs(t *testing.T) {
	if CompareVersion(100, "dev-b", 200, "dev-a") >= 0 {
		t.Error("expected smaller timestamp to compare less")
	}
	if CompareVersion(200, "dev-a", 200, "dev-b") >= 0 {
		t.Error("expected lexicographically smaller device ID to break tie")
	}
	if CompareVersion(200, "dev-a", 200, "dev-a") != 0 {
		t.Error("expected identical timestamp and device ID to compare equal")
	}
	if got := NextMonotonicMs(100, 150); got != 151 {
		t.Errorf("NextMonotonicMs(100, 150) = %d, want 151", got)
	}
	if got := NextMonotonicMs(150, 150); got != 151 {
		t.Errorf("NextMonotonicMs(150, 150) = %d, want 151", got)
	}
	if got := NextMonotonicMs(200, 150); got != 200 {
		t.Errorf("NextMonotonicMs(200, 150) = %d, want 200", got)
	}
}

func TestValidationHelpersAndStatus(t *testing.T) {
	if !StatusTodo.Valid() || !StatusDone.Valid() || !StatusWontDo.Valid() || TaskStatus("archived").Valid() {
		t.Error("TaskStatus.Valid returned unexpected result")
	}
	if got, err := ValidateTaskTitle("  Buy milk  "); err != nil || got != "Buy milk" {
		t.Errorf("ValidateTaskTitle = (%q, %v)", got, err)
	}
	if _, err := ValidateTaskTitle("   "); err == nil {
		t.Error("expected empty task title error")
	}
	if got, err := ValidateListName("  Work  "); err != nil || got != "Work" {
		t.Errorf("ValidateListName = (%q, %v)", got, err)
	}
	if _, err := ValidateListName(""); err == nil {
		t.Error("expected empty list name error")
	}
	display, norm, err := ValidateTagName("  #Deep   Work ")
	if err != nil || display != "Deep Work" || norm != "deep work" {
		t.Errorf("ValidateTagName = (%q, %q, %v)", display, norm, err)
	}
	// Idempotency across multiple leading '#' and spaces while preserving embedded '#'.
	for _, tc := range []struct {
		raw, wantDisplay, wantNorm string
	}{
		{"##Work", "Work", "work"},
		{"# # Deep   Work ", "Deep Work", "deep work"},
		{"c#1", "c#1", "c#1"},
		{"#c#1", "c#1", "c#1"},
		{"work#01950000-0000-7000-8000-000000000002", "work#01950000-0000-7000-8000-000000000002", "work#01950000-0000-7000-8000-000000000002"},
	} {
		d, n, err := ValidateTagName(tc.raw)
		if err != nil || d != tc.wantDisplay || n != tc.wantNorm {
			t.Errorf("ValidateTagName(%q) = (%q, %q, %v), want (%q, %q, nil)", tc.raw, d, n, err, tc.wantDisplay, tc.wantNorm)
		}
		d2, n2, err2 := ValidateTagName(d)
		if err2 != nil || d2 != d || n2 != n {
			t.Errorf("ValidateTagName not idempotent on %q -> %q: got (%q, %q, %v)", tc.raw, d, d2, n2, err2)
		}
	}
	for _, bad := range []string{"", "   ", "#   ", "##", "###", " # # "} {
		if _, _, err := ValidateTagName(bad); err == nil {
			t.Errorf("ValidateTagName(%q) expected empty tag name error", bad)
		}
	}
	if got, err := ValidateSubtaskTitle("  Step 1 "); err != nil || got != "Step 1" {
		t.Errorf("ValidateSubtaskTitle = (%q, %v)", got, err)
	}
	if _, err := ValidateSubtaskTitle(" "); err == nil {
		t.Error("expected empty subtask title error")
	}

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC).UnixMilli()
	gotEnd := time.UnixMilli(EndOfDayMs(now, "UTC", 0)).UTC()
	wantEnd := time.Date(2026, 6, 15, 23, 59, 59, 999_000_000, time.UTC)
	if !gotEnd.Equal(wantEnd) {
		t.Errorf("EndOfDayMs = %v, want %v", gotEnd, wantEnd)
	}
}

func TestParseLocalDueInput(t *testing.T) {
	ms, allDay, err := ParseLocalDueInput("2026-12-28", "Asia/Shanghai")
	if err != nil {
		t.Fatalf("ParseLocalDueInput date failed: %v", err)
	}
	if !allDay {
		t.Fatalf("expected allDay=true for YYYY-MM-DD")
	}
	shanghai := ResolveLocation("Asia/Shanghai")
	got := time.UnixMilli(ms).In(shanghai)
	want := time.Date(2026, 12, 28, 23, 59, 59, 999_000_000, shanghai)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	// Leap year valid date.
	if _, allDayLeap, err := ParseLocalDueInput("2024-02-29", "UTC"); err != nil || !allDayLeap {
		t.Fatalf("expected leap date 2024-02-29 to parse as all-day, got (%v, %v)", allDayLeap, err)
	}

	// Timed inputs (space and T separator).
	for _, raw := range []string{"2026-12-28 14:30", "2026-12-28T14:30"} {
		timedMs, timedAllDay, err := ParseLocalDueInput(raw, "UTC")
		if err != nil {
			t.Fatalf("ParseLocalDueInput(%q) failed: %v", raw, err)
		}
		if timedAllDay {
			t.Fatalf("expected allDay=false for %q", raw)
		}
		gotTimed := time.UnixMilli(timedMs).UTC()
		wantTimed := time.Date(2026, 12, 28, 14, 30, 0, 0, time.UTC)
		if !gotTimed.Equal(wantTimed) {
			t.Fatalf("ParseLocalDueInput(%q) = %v, want %v", raw, gotTimed, wantTimed)
		}
	}

	invalidCases := []string{
		"",
		"   ",
		"2026-02-30",
		"2025-02-29",
		"2026-13-01",
		"2026-12-28 25:00",
		"2026-12-28 14:60",
		"tomorrow",
		"2026/12/28",
	}
	for _, bad := range invalidCases {
		if _, _, err := ParseLocalDueInput(bad, "UTC"); err == nil {
			t.Errorf("expected error for invalid due input %q", bad)
		}
	}
}

func TestParseLocalDateTimeInput(t *testing.T) {
	shanghai := ResolveLocation("Asia/Shanghai")
	for _, raw := range []string{"2026-12-30 10:30", "2026-12-30T10:30", "  2026-12-30 10:30  "} {
		ms, err := ParseLocalDateTimeInput(raw, "Asia/Shanghai")
		if err != nil {
			t.Fatalf("ParseLocalDateTimeInput(%q) failed: %v", raw, err)
		}
		got := time.UnixMilli(ms).In(shanghai)
		want := time.Date(2026, 12, 30, 10, 30, 0, 0, shanghai)
		if !got.Equal(want) {
			t.Fatalf("ParseLocalDateTimeInput(%q) = %v, want %v", raw, got, want)
		}
	}

	for _, bad := range []string{
		"",
		"   ",
		"2026-12-30",
		"2026-02-30 10:00",
		"2026-12-30 25:00",
		"2026-12-30 10:60",
		"2026-12-30 10:30:00",
		"tomorrow 10:00",
	} {
		if _, err := ParseLocalDateTimeInput(bad, "UTC"); err == nil {
			t.Errorf("ParseLocalDateTimeInput(%q) expected error", bad)
		}
	}
}
