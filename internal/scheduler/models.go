// Package scheduler runs time-based rule automation. Schedules live as one JSON
// file per entry inside a directory, so they survive restarts, can be inspected
// or hand-edited, and need no database.
package scheduler

import "time"

const (
	// TriggerCron is a recurring cron expression (minute granularity).
	TriggerCron = "cron"
	// TriggerOnce fires a single time at an absolute timestamp.
	TriggerOnce = "once"

	// ActionSetRule enables or disables one controller rule.
	ActionSetRule = "set_rule"

	// DefaultTimezone is used when a cron trigger does not name one.
	DefaultTimezone = "Europe/Warsaw"
)

// Schedule is one entry: when to run (Trigger) and what to do (Action). ID is
// the file name and always wins over an id stored in the file body.
//
// There is no separate enabled flag: a schedule runs for as long as its file
// exists, and deleting the file is what stops it.
type Schedule struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Trigger Trigger    `json:"trigger"`
	Action  Action     `json:"action"`
	LastRun *time.Time `json:"lastRun,omitempty"`
	// NextRun is derived on read and never persisted.
	NextRun *time.Time `json:"nextRun,omitempty"`
}

// Trigger describes when a schedule fires.
type Trigger struct {
	Type     string `json:"type"`               // cron | once
	Expr     string `json:"expr,omitempty"`     // cron: "0 18 * * *"
	Timezone string `json:"timezone,omitempty"` // cron: IANA name, default Europe/Warsaw
	At       string `json:"at,omitempty"`       // once: RFC3339 timestamp
}

// Action describes what a schedule does when it fires.
type Action struct {
	Type    string `json:"type"`    // set_rule
	Rule    string `json:"rule"`    // canonical rule name
	Enabled bool   `json:"enabled"` // true = enable the rule, false = disable it
}

// disk returns a copy safe to persist (NextRun is derived, not stored).
func (s Schedule) disk() Schedule {
	s.NextRun = nil
	return s
}
