package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// RecurrenceFreq defines supported repeat frequencies.
type RecurrenceFreq string

const (
	FreqDaily   RecurrenceFreq = "daily"
	FreqWeekly  RecurrenceFreq = "weekly"
	FreqMonthly RecurrenceFreq = "monthly"
	FreqYearly  RecurrenceFreq = "yearly"
)

// Recurrence describes how a recurring task spawns its next occurrence upon completion.
type Recurrence struct {
	Freq     RecurrenceFreq `json:"freq"`
	Interval int            `json:"interval"`
	Weekdays []int          `json:"weekdays,omitempty"` // 0=Sunday .. 6=Saturday
	UntilMs  *int64         `json:"untilMs,omitempty"`
}

// ParseRecurrence decodes and validates a JSON recurrence rule string.
// An empty string returns (nil, nil).
func ParseRecurrence(raw string) (*Recurrence, error) {
	if raw == "" {
		return nil, nil
	}
	var r Recurrence
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return nil, fmt.Errorf("invalid recurrence JSON: %w", err)
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return &r, nil
}

// Validate checks recurrence fields for correctness.
func (r *Recurrence) Validate() error {
	if r == nil {
		return nil
	}
	switch r.Freq {
	case FreqDaily, FreqWeekly, FreqMonthly, FreqYearly:
	default:
		return fmt.Errorf("unsupported recurrence frequency %q", r.Freq)
	}
	if r.Interval < 1 || r.Interval > 365 {
		return errors.New("recurrence interval must be between 1 and 365")
	}
	for _, wd := range r.Weekdays {
		if wd < 0 || wd > 6 {
			return fmt.Errorf("weekday %d out of range 0..6", wd)
		}
	}
	return nil
}

// Encode serializes the recurrence to compact JSON.
func (r *Recurrence) Encode() (string, error) {
	if r == nil {
		return "", nil
	}
	if err := r.Validate(); err != nil {
		return "", err
	}
	normalized := *r
	if len(normalized.Weekdays) > 0 {
		days := slices.Clone(normalized.Weekdays)
		slices.Sort(days)
		normalized.Weekdays = slices.Compact(days)
	}
	b, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// NextOccurrence computes the next due timestamp in UTC milliseconds from baseDueMs.
// Time-of-day is preserved in tzName (falling back to time.Local, then time.UTC).
func NextOccurrence(baseDueMs int64, tzName string, r Recurrence) (int64, bool) {
	if err := r.Validate(); err != nil {
		return 0, false
	}
	loc := ResolveLocation(tzName)
	base := time.UnixMilli(baseDueMs).In(loc)

	var next time.Time
	switch r.Freq {
	case FreqDaily:
		next = addDatePreservingClock(base, 0, 0, r.Interval)
	case FreqWeekly:
		next = nextWeeklyOccurrence(base, r.Interval, r.Weekdays)
	case FreqMonthly:
		next = addMonthsClamped(base, r.Interval)
	case FreqYearly:
		next = addMonthsClamped(base, r.Interval*12)
	default:
		return 0, false
	}

	nextMs := next.UnixMilli()
	if r.UntilMs != nil && nextMs > *r.UntilMs {
		return 0, false
	}
	return nextMs, true
}

// ResolveLocation loads an IANA timezone name with safe local/UTC fallback.
func ResolveLocation(tzName string) *time.Location {
	if tzName != "" {
		if loc, err := time.LoadLocation(tzName); err == nil {
			return loc
		}
	}
	if time.Local != nil {
		return time.Local
	}
	return time.UTC
}

func addDatePreservingClock(t time.Time, years, months, days int) time.Time {
	target := t.AddDate(years, months, days)
	return time.Date(
		target.Year(), target.Month(), target.Day(),
		t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location(),
	)
}

func addMonthsClamped(t time.Time, deltaMonths int) time.Time {
	year, month, day := t.Date()
	totalMonths := (year * 12) + int(month-1) + deltaMonths
	targetYear := totalMonths / 12
	targetMonth := time.Month(totalMonths%12 + 1)
	maxDay := daysInMonth(targetYear, targetMonth)
	if day > maxDay {
		day = maxDay
	}
	return time.Date(
		targetYear, targetMonth, day,
		t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location(),
	)
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func nextWeeklyOccurrence(base time.Time, interval int, weekdays []int) time.Time {
	if len(weekdays) == 0 {
		return addDatePreservingClock(base, 0, 0, interval*7)
	}
	days := slices.Clone(weekdays)
	slices.Sort(days)
	days = slices.Compact(days)

	currentWD := int(base.Weekday())
	// Check for another scheduled weekday later in the same week.
	for _, wd := range days {
		if wd > currentWD {
			return addDatePreservingClock(base, 0, 0, wd-currentWD)
		}
	}
	// Wrap to the first scheduled weekday in the week `interval` weeks ahead.
	daysToStartOfWeek := -currentWD
	offset := daysToStartOfWeek + interval*7 + days[0]
	return addDatePreservingClock(base, 0, 0, offset)
}
