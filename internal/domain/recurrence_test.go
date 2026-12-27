package domain

import (
	"testing"
	"time"
)

func TestNextOccurrenceDailyWeeklyMonthlyYearly(t *testing.T) {
	loc := time.UTC

	// Daily interval 2
	base := time.Date(2026, 1, 10, 9, 30, 0, 0, loc)
	nextMs, ok := NextOccurrence(base.UnixMilli(), "UTC", Recurrence{Freq: FreqDaily, Interval: 2})
	if !ok {
		t.Fatal("expected daily next occurrence")
	}
	want := time.Date(2026, 1, 12, 9, 30, 0, 0, loc)
	if got := time.UnixMilli(nextMs).UTC(); !got.Equal(want) {
		t.Errorf("daily next = %v, want %v", got, want)
	}

	// Weekly on Mon(1)/Wed(3)/Fri(5), starting Mon -> Wed, then Fri -> next Mon (+interval)
	mon := time.Date(2026, 1, 5, 10, 0, 0, 0, loc) // Monday
	nextMs, ok = NextOccurrence(mon.UnixMilli(), "UTC", Recurrence{Freq: FreqWeekly, Interval: 2, Weekdays: []int{1, 3, 5}})
	if !ok {
		t.Fatal("expected weekly next occurrence")
	}
	wantWed := time.Date(2026, 1, 7, 10, 0, 0, 0, loc)
	if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantWed) {
		t.Errorf("weekly same-week next = %v, want %v", got, wantWed)
	}

	fri := time.Date(2026, 1, 9, 10, 0, 0, 0, loc) // Friday
	nextMs, ok = NextOccurrence(fri.UnixMilli(), "UTC", Recurrence{Freq: FreqWeekly, Interval: 2, Weekdays: []int{1, 3, 5}})
	if !ok {
		t.Fatal("expected weekly wrapped occurrence")
	}
	wantNextMon := time.Date(2026, 1, 19, 10, 0, 0, 0, loc)
	if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantNextMon) {
		t.Errorf("weekly wrapped next = %v, want %v", got, wantNextMon)
	}

	// Monthly clamping Jan 31 -> Feb 28 (non-leap 2026)
	jan31 := time.Date(2026, 1, 31, 8, 0, 0, 0, loc)
	nextMs, ok = NextOccurrence(jan31.UnixMilli(), "UTC", Recurrence{Freq: FreqMonthly, Interval: 1})
	if !ok {
		t.Fatal("expected monthly next occurrence")
	}
	wantFeb28 := time.Date(2026, 2, 28, 8, 0, 0, 0, loc)
	if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantFeb28) {
		t.Errorf("monthly clamped = %v, want %v", got, wantFeb28)
	}

	// Yearly clamping Feb 29 2024 -> Feb 28 2025
	leap := time.Date(2024, 2, 29, 8, 0, 0, 0, loc)
	nextMs, ok = NextOccurrence(leap.UnixMilli(), "UTC", Recurrence{Freq: FreqYearly, Interval: 1})
	if !ok {
		t.Fatal("expected yearly next occurrence")
	}
	wantNonLeap := time.Date(2025, 2, 28, 8, 0, 0, 0, loc)
	if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantNonLeap) {
		t.Errorf("yearly clamped = %v, want %v", got, wantNonLeap)
	}

	// UntilMs stops recurrence
	until := time.Date(2026, 1, 11, 0, 0, 0, 0, loc).UnixMilli()
	if _, ok := NextOccurrence(base.UnixMilli(), "UTC", Recurrence{Freq: FreqDaily, Interval: 2, UntilMs: &until}); ok {
		t.Error("expected UntilMs to stop recurrence")
	}
}
