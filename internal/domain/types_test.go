package domain

import (
	"regexp"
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
		if got := tc.priority.Quadrant(); got != tc.quadrant {
			t.Errorf("Priority(%d).Quadrant() = %d, want %d", tc.priority, got, tc.quadrant)
		}
		gotP, err := PriorityFromQuadrant(tc.quadrant)
		if err != nil || gotP != tc.priority {
			t.Errorf("PriorityFromQuadrant(%d) = (%d, %v), want (%d, nil)", tc.quadrant, gotP, err, tc.priority)
		}
	}

	if _, err := PriorityFromQuadrant(0); err == nil {
		t.Error("expected error for quadrant 0")
	}
	if _, err := PriorityFromQuadrant(5); err == nil {
		t.Error("expected error for quadrant 5")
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
	if got := NextMonotonicMs(200, 150); got != 200 {
		t.Errorf("NextMonotonicMs(200, 150) = %d, want 200", got)
	}
}
