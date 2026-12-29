package domain

import (
	"strings"
)

// QuickAddParsed holds the structured fields extracted from a quick-add input line.
type QuickAddParsed struct {
	Title     string
	Priority  *Priority
	DueAtMs   *int64
	DueAllDay bool
	TagNames  []string
}

// ParseQuickAdd extracts lightweight inline tokens from a quick-add sentence:
//   - Priority: !高/!high/!3, !中/!med/!medium/!2, !低/!low/!1, !无/!none/!0
//   - Relative date: 今天/today, 明天/tomorrow, 后天, 下周/nextweek
//   - Tags: #tagName
func ParseQuickAdd(raw string, nowMs int64, tzName string) QuickAddParsed {
	tokens := strings.Fields(strings.TrimSpace(raw))
	var (
		titleParts []string
		priority   *Priority
		dueAtMs    *int64
		tags       []string
		seenTags   = make(map[string]bool)
	)

	for _, tok := range tokens {
		if p, ok := parsePriorityToken(tok); ok {
			priority = &p
			continue
		}
		if offset, ok := parseRelativeDateToken(tok); ok {
			d := EndOfDayMs(nowMs, tzName, offset)
			dueAtMs = &d
			continue
		}
		if strings.HasPrefix(tok, "#") && len(tok) > 1 {
			display, norm, err := ValidateTagName(tok)
			if err == nil {
				if !seenTags[norm] {
					seenTags[norm] = true
					tags = append(tags, display)
				}
				continue
			}
		}
		titleParts = append(titleParts, tok)
	}

	title := strings.TrimSpace(strings.Join(titleParts, " "))
	if title == "" {
		title = strings.TrimSpace(raw)
	}

	return QuickAddParsed{
		Title:     title,
		Priority:  priority,
		DueAtMs:   dueAtMs,
		DueAllDay: dueAtMs != nil,
		TagNames:  tags,
	}
}

func parsePriorityToken(tok string) (Priority, bool) {
	switch strings.ToLower(tok) {
	case "!高", "!high", "!3", "！高":
		return PriorityHigh, true
	case "!中", "!med", "!medium", "!2", "！中":
		return PriorityMedium, true
	case "!低", "!low", "!1", "！低":
		return PriorityLow, true
	case "!无", "!none", "!0", "！无":
		return PriorityNone, true
	default:
		return PriorityNone, false
	}
}

func parseRelativeDateToken(tok string) (int, bool) {
	switch strings.ToLower(tok) {
	case "今天", "today":
		return 0, true
	case "明天", "tomorrow":
		return 1, true
	case "后天":
		return 2, true
	case "下周", "nextweek":
		return 7, true
	default:
		return 0, false
	}
}
