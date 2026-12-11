package scheduler

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// cronParser accepts the standard 5 fields (minute hour day-of-month month
// day-of-week) plus descriptors such as @daily.
var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Validate reports whether the trigger is well formed.
func (t Trigger) Validate() error {
	switch strings.ToLower(strings.TrimSpace(t.Type)) {
	case TriggerCron:
		if strings.TrimSpace(t.Expr) == "" {
			return fmt.Errorf("cron trigger requires an expression")
		}
		if _, err := parseCron(t.Expr, t.Timezone); err != nil {
			return err
		}
		return nil
	case TriggerOnce:
		raw := strings.TrimSpace(t.At)
		if raw == "" {
			return fmt.Errorf("once trigger requires a date-time")
		}
		if _, err := time.Parse(time.RFC3339, raw); err != nil {
			return fmt.Errorf("once trigger date-time must be RFC3339, e.g. 2026-03-14T18:00:00+01:00")
		}
		return nil
	default:
		return fmt.Errorf("trigger type must be %q or %q", TriggerCron, TriggerOnce)
	}
}

// Next returns the first activation strictly after "after". The zero time means
// there is none left (a one-shot whose moment has passed, or an unmatched spec).
//
// A cron trigger is evaluated in its own timezone but the result carries the
// location of "after" (that is how cron.Schedule behaves), so callers compare
// instants, not wall-clock fields.
func (t Trigger) Next(after time.Time) (time.Time, error) {
	switch strings.ToLower(strings.TrimSpace(t.Type)) {
	case TriggerCron:
		schedule, err := parseCron(t.Expr, t.Timezone)
		if err != nil {
			return time.Time{}, err
		}
		return schedule.Next(after), nil
	case TriggerOnce:
		at, err := t.OnceAt()
		if err != nil {
			return time.Time{}, fmt.Errorf("once trigger date-time must be RFC3339, e.g. 2026-03-14T18:00:00+01:00")
		}
		if at.After(after) {
			return at, nil
		}
		return time.Time{}, nil
	default:
		return time.Time{}, fmt.Errorf("trigger type must be %q or %q", TriggerCron, TriggerOnce)
	}
}

// OnceAt returns the absolute instant of a one-shot trigger.
func (t Trigger) OnceAt() (time.Time, error) {
	return time.Parse(time.RFC3339, strings.TrimSpace(t.At))
}

// Location resolves the trigger timezone, defaulting to Europe/Warsaw.
func (t Trigger) Location() (*time.Location, error) {
	return resolveLocation(t.Timezone)
}

// parseCron builds a schedule whose activations are evaluated in the trigger's
// timezone: SpecSchedule.Location drives the location of the returned time.
func parseCron(expr, timezone string) (cron.Schedule, error) {
	schedule, err := cronParser.Parse(strings.TrimSpace(expr))
	if err != nil {
		return nil, fmt.Errorf("invalid cron expression: %w", err)
	}
	location, err := resolveLocation(timezone)
	if err != nil {
		return nil, err
	}
	if spec, ok := schedule.(*cron.SpecSchedule); ok {
		spec.Location = location
	}
	return schedule, nil
}

func resolveLocation(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = DefaultTimezone
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("unknown timezone %q", name)
	}
	return location, nil
}
