package domain

import (
	"strings"
	"testing"
	"time"
)

func TestNextOccurrenceDailyWeeklyMonthlyYearly(t *testing.T) {
	loc := time.UTC

	t.Run("daily_interval", func(t *testing.T) {
		base := time.Date(2026, 1, 10, 9, 30, 0, 0, loc)
		nextMs, ok := NextOccurrence(base.UnixMilli(), "UTC", Recurrence{Freq: FreqDaily, Interval: 2})
		if !ok {
			t.Fatal("expected daily next occurrence")
		}
		want := time.Date(2026, 1, 12, 9, 30, 0, 0, loc)
		if got := time.UnixMilli(nextMs).UTC(); !got.Equal(want) {
			t.Errorf("daily next = %v, want %v", got, want)
		}
	})

	t.Run("weekly_with_and_without_weekdays", func(t *testing.T) {
		mon := time.Date(2026, 1, 5, 10, 0, 0, 0, loc)
		nextMs, ok := NextOccurrence(mon.UnixMilli(), "UTC", Recurrence{Freq: FreqWeekly, Interval: 2, Weekdays: []int{1, 3, 5}})
		if !ok {
			t.Fatal("expected weekly next occurrence")
		}
		wantWed := time.Date(2026, 1, 7, 10, 0, 0, 0, loc)
		if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantWed) {
			t.Errorf("weekly same-week next = %v, want %v", got, wantWed)
		}

		fri := time.Date(2026, 1, 9, 10, 0, 0, 0, loc)
		nextMs, ok = NextOccurrence(fri.UnixMilli(), "UTC", Recurrence{Freq: FreqWeekly, Interval: 2, Weekdays: []int{1, 3, 5}})
		if !ok {
			t.Fatal("expected weekly wrapped occurrence")
		}
		wantNextMon := time.Date(2026, 1, 19, 10, 0, 0, 0, loc)
		if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantNextMon) {
			t.Errorf("weekly wrapped next = %v, want %v", got, wantNextMon)
		}

		plainNextMs, ok := NextOccurrence(mon.UnixMilli(), "UTC", Recurrence{Freq: FreqWeekly, Interval: 2})
		if !ok {
			t.Fatal("expected plain weekly next occurrence")
		}
		wantTwoWeeks := time.Date(2026, 1, 19, 10, 0, 0, 0, loc)
		if got := time.UnixMilli(plainNextMs).UTC(); !got.Equal(wantTwoWeeks) {
			t.Errorf("plain weekly next = %v, want %v", got, wantTwoWeeks)
		}
	})

	t.Run("monthly_and_yearly_clamping", func(t *testing.T) {
		jan31 := time.Date(2026, 1, 31, 8, 0, 0, 0, loc)
		nextMs, ok := NextOccurrence(jan31.UnixMilli(), "UTC", Recurrence{Freq: FreqMonthly, Interval: 1})
		if !ok {
			t.Fatal("expected monthly next occurrence")
		}
		wantFeb28 := time.Date(2026, 2, 28, 8, 0, 0, 0, loc)
		if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantFeb28) {
			t.Errorf("monthly clamped = %v, want %v", got, wantFeb28)
		}

		leap := time.Date(2024, 2, 29, 8, 0, 0, 0, loc)
		nextMs, ok = NextOccurrence(leap.UnixMilli(), "UTC", Recurrence{Freq: FreqYearly, Interval: 1})
		if !ok {
			t.Fatal("expected yearly next occurrence")
		}
		wantNonLeap := time.Date(2025, 2, 28, 8, 0, 0, 0, loc)
		if got := time.UnixMilli(nextMs).UTC(); !got.Equal(wantNonLeap) {
			t.Errorf("yearly clamped = %v, want %v", got, wantNonLeap)
		}
	})

	t.Run("until_stops_recurrence", func(t *testing.T) {
		base := time.Date(2026, 1, 10, 9, 30, 0, 0, loc)
		until := time.Date(2026, 1, 11, 0, 0, 0, 0, loc).UnixMilli()
		if _, ok := NextOccurrence(base.UnixMilli(), "UTC", Recurrence{Freq: FreqDaily, Interval: 2, UntilMs: &until}); ok {
			t.Error("expected UntilMs to stop recurrence")
		}
	})
}

func TestRecurrenceParseValidateAndEncode(t *testing.T) {
	t.Run("parse_empty_returns_nil", func(t *testing.T) {
		got, err := ParseRecurrence("")
		if err != nil || got != nil {
			t.Fatalf("ParseRecurrence(\"\") = (%+v, %v), want (nil, nil)", got, err)
		}
	})

	t.Run("encode_sorts_and_deduplicates_weekdays", func(t *testing.T) {
		r := &Recurrence{Freq: FreqWeekly, Interval: 1, Weekdays: []int{5, 1, 3, 1}}
		raw, err := r.Encode()
		if err != nil {
			t.Fatalf("Encode failed: %v", err)
		}
		want := `{"freq":"weekly","interval":1,"weekdays":[1,3,5]}`
		if raw != want {
			t.Errorf("Encode() = %s, want %s", raw, want)
		}
		parsed, err := ParseRecurrence(raw)
		if err != nil || parsed == nil || parsed.Freq != FreqWeekly || parsed.Interval != 1 {
			t.Fatalf("ParseRecurrence(%s) = (%+v, %v)", raw, parsed, err)
		}
	})

	t.Run("invalid_rules_rejected", func(t *testing.T) {
		badCases := []struct {
			raw     string
			wantErr string
		}{
			{`{bad json`, "invalid recurrence JSON"},
			{`{"freq":"hourly","interval":1}`, "unsupported recurrence frequency"},
			{`{"freq":"daily","interval":0}`, "interval must be between 1 and 365"},
			{`{"freq":"daily","interval":366}`, "interval must be between 1 and 365"},
			{`{"freq":"weekly","interval":1,"weekdays":[7]}`, "out of range 0..6"},
		}
		for _, tc := range badCases {
			if _, err := ParseRecurrence(tc.raw); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("ParseRecurrence(%s) err = %v, want substring %q", tc.raw, err, tc.wantErr)
			}
		}
	})

	t.Run("resolve_location_handles_valid_and_invalid_tz", func(t *testing.T) {
		if loc := ResolveLocation("Asia/Shanghai"); loc.String() != "Asia/Shanghai" {
			t.Errorf("ResolveLocation(Asia/Shanghai) = %s", loc.String())
		}
		if loc := ResolveLocation("Not/A_Zone"); loc == nil {
			t.Error("expected non-nil fallback location for invalid timezone")
		}
	})
}
