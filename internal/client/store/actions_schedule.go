package store

import (
	"fmt"
	"strings"
	"time"

	"github.com/futuretea/tickgo/internal/domain"
)

func hasTimeBlockInput(op ActionOp) bool {
	return op.StartDate != nil || op.StartAtMs != nil || op.DurationMin != nil
}

func validateScheduleInputs(op ActionOp, tzName string) error {
	if err := validateDueInputs(op, tzName); err != nil {
		return err
	}
	if err := validateTimeBlockInputs(op, tzName); err != nil {
		return err
	}
	if err := validateRemindInputs(op, tzName); err != nil {
		return err
	}
	return validateNotesAndCompletionInputs(op, tzName)
}

func validateDueInputs(op ActionOp, tzName string) error {
	if op.ClearDue && (op.DueDate != nil || op.DueAtMs != nil || hasTimeBlockInput(op)) {
		return fmt.Errorf("%w: clearDue cannot be combined with due or time-block fields", ErrActionValidation)
	}
	if op.DueDate != nil && op.DueAtMs != nil {
		return fmt.Errorf("%w: dueDate and dueAtMs are mutually exclusive", ErrActionValidation)
	}
	if op.DueDate != nil {
		_, allDay, err := domain.ParseLocalDueInput(*op.DueDate, tzName)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
		if allDay && hasTimeBlockInput(op) {
			return fmt.Errorf("%w: all-day dueDate cannot be combined with time-block fields", ErrActionValidation)
		}
	}
	if op.DueAllDay != nil && *op.DueAllDay && hasTimeBlockInput(op) {
		return fmt.Errorf("%w: dueAllDay=true cannot be combined with time-block fields", ErrActionValidation)
	}
	return nil
}

func validateTimeBlockInputs(op ActionOp, tzName string) error {
	if op.ClearTimeBlock && hasTimeBlockInput(op) {
		return fmt.Errorf("%w: clearTimeBlock cannot be combined with startDate, startAtMs, or durationMin", ErrActionValidation)
	}
	if op.StartDate != nil && op.StartAtMs != nil {
		return fmt.Errorf("%w: startDate and startAtMs are mutually exclusive", ErrActionValidation)
	}
	if op.StartDate != nil {
		if _, err := domain.ParseLocalDateTimeInput(*op.StartDate, tzName); err != nil {
			return fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
	}
	if op.StartAtMs != nil && *op.StartAtMs <= 0 {
		return fmt.Errorf("%w: startAtMs must be positive", ErrActionValidation)
	}
	if op.DurationMin != nil {
		d := *op.DurationMin
		if d < domain.MinTimeBlockMinutes || d > domain.MaxTimeBlockMinutes {
			return fmt.Errorf("%w: durationMin must be between %d and %d minutes", ErrActionValidation, domain.MinTimeBlockMinutes, domain.MaxTimeBlockMinutes)
		}
	}
	return nil
}

func validateRemindInputs(op ActionOp, tzName string) error {
	if op.ClearRemind && (op.RemindDate != nil || op.RemindAtMs != nil) {
		return fmt.Errorf("%w: clearRemind cannot be combined with remindDate or remindAtMs", ErrActionValidation)
	}
	if op.RemindDate != nil && op.RemindAtMs != nil {
		return fmt.Errorf("%w: remindDate and remindAtMs are mutually exclusive", ErrActionValidation)
	}
	if op.RemindDate != nil {
		if _, err := domain.ParseLocalDateTimeInput(*op.RemindDate, tzName); err != nil {
			return fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
	}
	if op.RemindAtMs != nil && *op.RemindAtMs <= 0 {
		return fmt.Errorf("%w: remindAtMs must be positive", ErrActionValidation)
	}
	return nil
}

func validateNotesAndCompletionInputs(op ActionOp, tzName string) error {
	if op.AppendNotes != nil {
		if op.Op != OpUpdateTask {
			return fmt.Errorf("%w: appendNotes is only supported in update_task", ErrActionValidation)
		}
		if op.Notes != nil {
			return fmt.Errorf("%w: notes and appendNotes are mutually exclusive", ErrActionValidation)
		}
		if strings.TrimSpace(*op.AppendNotes) == "" {
			return fmt.Errorf("%w: appendNotes cannot be empty", ErrActionValidation)
		}
	}
	return validateCompletionInputs(op, tzName)
}

func validateCompletionInputs(op ActionOp, tzName string) error {
	hasComp := op.CompletedDate != nil || op.CompletedAtMs != nil
	if hasComp && op.Op != OpCreateTask {
		return fmt.Errorf("%w: completedDate and completedAtMs are only supported in create_task", ErrActionValidation)
	}
	if op.CompletedDate != nil && op.CompletedAtMs != nil {
		return fmt.Errorf("%w: completedDate and completedAtMs are mutually exclusive", ErrActionValidation)
	}
	if op.CompletedDate != nil {
		if _, _, err := domain.ParseLocalDueInput(*op.CompletedDate, tzName); err != nil {
			return fmt.Errorf("%w: invalid completedDate: %v", ErrActionValidation, err)
		}
	}
	if op.CompletedAtMs != nil && *op.CompletedAtMs <= 0 {
		return fmt.Errorf("%w: completedAtMs must be positive", ErrActionValidation)
	}
	if op.Op == OpCreateTask {
		status := domain.StatusTodo
		if op.Status != nil {
			if !op.Status.Valid() {
				return fmt.Errorf("%w: invalid status %q", ErrActionValidation, *op.Status)
			}
			status = *op.Status
		}
		if status == domain.StatusTodo && hasComp {
			return fmt.Errorf("%w: completedDate/completedAtMs require status=done or status=wont_do", ErrActionValidation)
		}
	}
	return nil
}

type resolvedCreateSchedule struct {
	dueAtMs     *int64
	dueAllDay   bool
	startAtMs   *int64
	durationMin int
	remindAtMs  *int64
}

func resolveCreateSchedule(op ActionOp, tzName string) (resolvedCreateSchedule, error) {
	dueAtMs, dueAllDay, err := resolveDueValues(op, tzName)
	if err != nil {
		return resolvedCreateSchedule{}, err
	}
	startAtMs, err := resolveStartValue(op, tzName)
	if err != nil {
		return resolvedCreateSchedule{}, err
	}
	durationMin := 0
	if op.DurationMin != nil {
		durationMin = *op.DurationMin
	} else if startAtMs != nil {
		durationMin = domain.DefaultTimeBlockMinutes
	}
	if err := domain.ValidateTimeBlock(startAtMs, durationMin); err != nil {
		return resolvedCreateSchedule{}, fmt.Errorf("%w: %v", ErrActionValidation, err)
	}
	if startAtMs != nil {
		dueAllDay = false
		if dueAtMs == nil {
			endMs := domain.TimeBlockDueAtMs(*startAtMs, durationMin, tzName)
			dueAtMs = &endMs
		}
	}
	remindAtMs, err := resolveRemindValue(op, tzName)
	if err != nil {
		return resolvedCreateSchedule{}, err
	}
	return resolvedCreateSchedule{
		dueAtMs:     dueAtMs,
		dueAllDay:   dueAllDay,
		startAtMs:   startAtMs,
		durationMin: durationMin,
		remindAtMs:  remindAtMs,
	}, nil
}

func resolveCreateStatusAndCompletion(op ActionOp, tzName string, fallbackNowMs int64) (domain.TaskStatus, *int64, error) {
	status := domain.StatusTodo
	if op.Status != nil {
		status = *op.Status
	}
	if status == domain.StatusTodo {
		return status, nil, nil
	}
	if op.CompletedDate != nil {
		ms, _, err := domain.ParseLocalDueInput(*op.CompletedDate, tzName)
		if err != nil {
			return "", nil, fmt.Errorf("%w: invalid completedDate: %v", ErrActionValidation, err)
		}
		return status, &ms, nil
	}
	if op.CompletedAtMs != nil {
		v := *op.CompletedAtMs
		return status, &v, nil
	}
	v := fallbackNowMs
	return status, &v, nil
}

func applyBatchSchedulePatch(task *domain.Task, op ActionOp, tzName string) error {
	if err := applyBatchDuePatch(task, op, tzName); err != nil {
		return err
	}
	if err := applyBatchTimeBlockPatch(task, op, tzName); err != nil {
		return err
	}
	if err := applyBatchRemindPatch(task, op, tzName); err != nil {
		return err
	}
	if op.RecurrenceRule != nil {
		recur, err := validateOptionalRecurrence(op.RecurrenceRule)
		if err != nil {
			return err
		}
		task.RecurrenceRule = recur
	}
	return nil
}

func applyBatchDuePatch(task *domain.Task, op ActionOp, tzName string) error {
	if op.ClearDue {
		task.DueAtMs = nil
		task.DueAllDay = false
		task.StartAtMs = nil
		task.DurationMin = 0
		return nil
	}
	if op.DueDate != nil || op.DueAtMs != nil {
		ms, allDay, err := resolveDueValues(op, tzName)
		if err != nil {
			return err
		}
		canShift := !op.ClearTimeBlock && !hasTimeBlockInput(op) && op.DueDate != nil && op.DueAllDay == nil && allDay
		if canShift && shiftTaskTimeBlockToDate(task, *op.DueDate, tzName) {
			return nil
		}
		task.DueAtMs = ms
		task.DueAllDay = allDay
		task.DueTZ = tzName
		if !hasTimeBlockInput(op) {
			task.StartAtMs = nil
			task.DurationMin = 0
		}
		return nil
	}
	if op.DueAllDay != nil {
		task.DueAllDay = *op.DueAllDay
		if *op.DueAllDay {
			task.StartAtMs = nil
			task.DurationMin = 0
		}
	}
	return nil
}

func applyBatchTimeBlockPatch(task *domain.Task, op ActionOp, tzName string) error {
	if op.ClearDue || op.ClearTimeBlock {
		task.StartAtMs = nil
		task.DurationMin = 0
		return nil
	}
	if !hasTimeBlockInput(op) {
		return nil
	}
	startAtMs, err := resolveStartValue(op, tzName)
	if err != nil {
		return err
	}
	if startAtMs != nil {
		task.StartAtMs = startAtMs
		if op.DurationMin == nil && task.DurationMin == 0 {
			task.DurationMin = domain.DefaultTimeBlockMinutes
		}
		task.DueTZ = tzName
	}
	if op.DurationMin != nil {
		task.DurationMin = *op.DurationMin
	}
	if err := domain.ValidateTimeBlock(task.StartAtMs, task.DurationMin); err != nil {
		return fmt.Errorf("%w: %v", ErrActionValidation, err)
	}
	if task.StartAtMs != nil {
		effTZ := strings.TrimSpace(task.DueTZ)
		if effTZ == "" {
			effTZ = tzName
			task.DueTZ = tzName
		}
		task.DueAllDay = false
		if op.DueDate == nil && op.DueAtMs == nil {
			endMs := domain.TimeBlockDueAtMs(*task.StartAtMs, task.DurationMin, effTZ)
			task.DueAtMs = &endMs
		}
	}
	return nil
}

func applyBatchRemindPatch(task *domain.Task, op ActionOp, tzName string) error {
	if op.ClearRemind {
		task.RemindAtMs = nil
		return nil
	}
	remindAtMs, err := resolveRemindValue(op, tzName)
	if err != nil {
		return err
	}
	if remindAtMs != nil {
		task.RemindAtMs = remindAtMs
	}
	return nil
}

func applyBatchAppendNotes(existing, rawAppend string) string {
	addition := strings.TrimSpace(rawAppend)
	if strings.TrimSpace(existing) == "" {
		return addition
	}
	return strings.TrimRight(existing, "\r\n") + "\n" + addition
}

func resolveDueValues(op ActionOp, tzName string) (*int64, bool, error) {
	if op.DueDate != nil {
		ms, allDay, err := domain.ParseLocalDueInput(*op.DueDate, tzName)
		if err != nil {
			return nil, false, fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
		if op.DueAllDay != nil {
			allDay = *op.DueAllDay
		}
		return &ms, allDay, nil
	}
	if op.DueAtMs != nil {
		v := *op.DueAtMs
		allDay := op.DueAllDay != nil && *op.DueAllDay
		return &v, allDay, nil
	}
	return nil, false, nil
}

func resolveStartValue(op ActionOp, tzName string) (*int64, error) {
	if op.StartDate != nil {
		ms, err := domain.ParseLocalDateTimeInput(*op.StartDate, tzName)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
		return &ms, nil
	}
	if op.StartAtMs != nil {
		v := *op.StartAtMs
		return &v, nil
	}
	return nil, nil
}

func resolveRemindValue(op ActionOp, tzName string) (*int64, error) {
	if op.RemindDate != nil {
		ms, err := domain.ParseLocalDateTimeInput(*op.RemindDate, tzName)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrActionValidation, err)
		}
		return &ms, nil
	}
	if op.RemindAtMs != nil {
		v := *op.RemindAtMs
		return &v, nil
	}
	return nil, nil
}

func shiftTaskTimeBlockToDate(task *domain.Task, rawDate, fallbackTZ string) bool {
	if task.StartAtMs == nil || task.DurationMin <= 0 {
		return false
	}
	effTZ := strings.TrimSpace(task.DueTZ)
	if effTZ == "" {
		effTZ = strings.TrimSpace(fallbackTZ)
	}
	loc := domain.ResolveLocation(effTZ)
	targetDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(rawDate), loc)
	if err != nil {
		return false
	}
	origStart := time.UnixMilli(*task.StartAtMs).In(loc)
	shiftedStart := time.Date(
		targetDate.Year(), targetDate.Month(), targetDate.Day(),
		origStart.Hour(), origStart.Minute(), origStart.Second(), origStart.Nanosecond(), loc,
	).UnixMilli()
	dueMs := domain.TimeBlockDueAtMs(shiftedStart, task.DurationMin, effTZ)
	task.StartAtMs = &shiftedStart
	task.DueAtMs = &dueMs
	task.DueAllDay = false
	if effTZ != "" {
		task.DueTZ = effTZ
	}
	return true
}
