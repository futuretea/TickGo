package domain

import (
	"errors"
	"strings"
	"time"
	"unicode"
)

// SmartView identifies the built-in and custom task filters.
type SmartView string

const (
	ViewInbox     SmartView = "inbox"
	ViewToday     SmartView = "today"
	ViewNext7Days SmartView = "next7"
	ViewAll       SmartView = "all"
	ViewCompleted SmartView = "completed"
	ViewList      SmartView = "list"
	ViewTag       SmartView = "tag"
)

// Valid reports whether v is a supported smart view identifier.
func (v SmartView) Valid() bool {
	switch v {
	case ViewInbox, ViewToday, ViewNext7Days, ViewAll, ViewCompleted, ViewList, ViewTag:
		return true
	default:
		return false
	}
}

// ValidateListName normalizes and checks a custom list name.
func ValidateListName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("list name cannot be empty")
	}
	return name, nil
}

// ValidateTagName normalizes a tag name and returns both display and normalized forms.
func ValidateTagName(raw string) (display string, normalized string, err error) {
	trimmed := strings.TrimSpace(strings.TrimLeftFunc(raw, func(r rune) bool {
		return r == '#' || unicode.IsSpace(r)
	}))
	if trimmed == "" {
		return "", "", errors.New("tag name cannot be empty")
	}
	collapsed := strings.Join(strings.Fields(trimmed), " ")
	return collapsed, strings.ToLower(collapsed), nil
}

// ValidateSubtaskTitle normalizes and checks a subtask title.
func ValidateSubtaskTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", errors.New("subtask title cannot be empty")
	}
	return title, nil
}

// EndOfDayMs returns the last millisecond (23:59:59.999) of the local calendar day containing nowMs.
func EndOfDayMs(nowMs int64, tzName string, addDays int) int64 {
	loc := ResolveLocation(tzName)
	t := time.UnixMilli(nowMs).In(loc)
	nextMidnight := time.Date(t.Year(), t.Month(), t.Day()+1+addDays, 0, 0, 0, 0, loc)
	return nextMidnight.UnixMilli() - 1
}

// TimeBlockDueAtMs returns the effective due timestamp for a time block, capped at the
// last millisecond (23:59:59.999) of the block's start calendar day in tzName so blocks
// ending at midnight stay on the same day across Today/Next7 queries and due badges.
func TimeBlockDueAtMs(startAtMs int64, durationMin int, tzName string) int64 {
	endMs := startAtMs + int64(durationMin)*60_000
	dayEnd := EndOfDayMs(startAtMs, tzName, 0)
	if endMs > dayEnd {
		return dayEnd
	}
	return endMs
}

// ParseLocalDueInput parses a local calendar date ("YYYY-MM-DD") or date-time
// ("YYYY-MM-DD HH:MM" / "YYYY-MM-DDTHH:MM") in tzName into Unix milliseconds and all-day flag.
func ParseLocalDueInput(raw, tzName string) (dueAtMs int64, allDay bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false, errors.New("due date cannot be empty")
	}
	loc := ResolveLocation(tzName)
	if len(s) == 10 {
		t, parseErr := time.ParseInLocation("2006-01-02", s, loc)
		if parseErr != nil {
			return 0, false, errors.New("invalid due date, expected YYYY-MM-DD or YYYY-MM-DD HH:MM")
		}
		nextMidnight := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, loc)
		return nextMidnight.UnixMilli() - 1, true, nil
	}
	if len(s) == 16 && (s[10] == ' ' || s[10] == 'T') {
		normalized := s[:10] + " " + s[11:]
		t, parseErr := time.ParseInLocation("2006-01-02 15:04", normalized, loc)
		if parseErr != nil {
			return 0, false, errors.New("invalid due date-time, expected YYYY-MM-DD HH:MM")
		}
		return t.UnixMilli(), false, nil
	}
	return 0, false, errors.New("invalid due date format, expected YYYY-MM-DD or YYYY-MM-DD HH:MM")
}

// ParseLocalDateTimeInput parses a strict local date-time ("YYYY-MM-DD HH:MM" or "YYYY-MM-DDTHH:MM")
// in tzName into Unix milliseconds, rejecting date-only strings.
func ParseLocalDateTimeInput(raw, tzName string) (int64, error) {
	s := strings.TrimSpace(raw)
	if len(s) != 16 || (s[10] != ' ' && s[10] != 'T') {
		return 0, errors.New("invalid date-time format, expected YYYY-MM-DD HH:MM")
	}
	normalized := s[:10] + " " + s[11:]
	t, err := time.ParseInLocation("2006-01-02 15:04", normalized, ResolveLocation(tzName))
	if err != nil {
		return 0, errors.New("invalid date-time, expected YYYY-MM-DD HH:MM")
	}
	return t.UnixMilli(), nil
}
