package domain

import (
	"errors"
	"strings"
	"time"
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
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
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
