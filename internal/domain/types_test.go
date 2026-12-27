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
	if _, _, err := ValidateTagName("#   "); err == nil {
		t.Error("expected empty tag name error")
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
