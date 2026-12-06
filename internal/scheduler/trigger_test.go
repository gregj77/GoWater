package scheduler

import (
	"testing"
	"time"
)

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return location
}

func TestTriggerValidateAcceptsSupportedForms(t *testing.T) {
	valid := []Trigger{
		{Type: TriggerCron, Expr: "0 18 * * *", Timezone: "Europe/Warsaw"},
		{Type: TriggerCron, Expr: "0 0 15 10 *"},
		{Type: TriggerCron, Expr: "@daily"},
		{Type: TriggerOnce, At: "2026-03-14T18:00:00+01:00"},
	}
	for _, trigger := range valid {
		if err := trigger.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", trigger, err)
		}
	}
}

func TestTriggerValidateRejectsBadInput(t *testing.T) {
	invalid := []Trigger{
		{Type: TriggerCron},
		{Type: TriggerCron, Expr: "not a cron"},
		{Type: TriggerCron, Expr: "0 18 * * *", Timezone: "Mars/Olympus"},
		{Type: TriggerOnce},
		{Type: TriggerOnce, At: "2026-03-14 18:00"},
		{Type: "sometimes", Expr: "0 18 * * *"},
		{Type: ""},
	}
	for _, trigger := range invalid {
		if err := trigger.Validate(); err == nil {
			t.Errorf("Validate(%+v) = nil, want an error", trigger)
		}
	}
}

func TestTriggerNextYearlyCronUsesTimezone(t *testing.T) {
	trigger := Trigger{Type: TriggerCron, Expr: "0 0 15 10 *", Timezone: "Europe/Warsaw"}

	next, err := trigger.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	want := time.Date(2026, 10, 15, 0, 0, 0, 0, mustLocation(t, "Europe/Warsaw"))
	if !next.Equal(want) {
		t.Errorf("next = %v, want %v", next, want)
	}
	// The cron fields are evaluated in the schedule's own timezone, so the
	// activation lands on Warsaw midnight even though input and output are UTC.
	local := next.In(mustLocation(t, "Europe/Warsaw"))
	if local.Day() != 15 || local.Month() != time.October || local.Hour() != 0 {
		t.Errorf("activation in Europe/Warsaw = %v, want 15 Oct 00:00", local)
	}
}

func TestTriggerNextDailyCron(t *testing.T) {
	trigger := Trigger{Type: TriggerCron, Expr: "0 18 * * *", Timezone: "Europe/Warsaw"}
	location := mustLocation(t, "Europe/Warsaw")

	next, err := trigger.Next(time.Date(2026, 3, 14, 17, 30, 0, 0, location))
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if want := time.Date(2026, 3, 14, 18, 0, 0, 0, location); !next.Equal(want) {
		t.Errorf("next = %v, want %v", next, want)
	}

	next, err = trigger.Next(time.Date(2026, 3, 14, 18, 0, 0, 0, location))
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if want := time.Date(2026, 3, 15, 18, 0, 0, 0, location); !next.Equal(want) {
		t.Errorf("next after the moment = %v, want %v", next, want)
	}
}

func TestTriggerNextOnce(t *testing.T) {
	trigger := Trigger{Type: TriggerOnce, At: "2026-03-14T18:00:00+01:00"}
	at, err := trigger.OnceAt()
	if err != nil {
		t.Fatalf("OnceAt: %v", err)
	}

	next, err := trigger.Next(at.Add(-time.Hour))
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if !next.Equal(at) {
		t.Errorf("next = %v, want %v", next, at)
	}

	next, err = trigger.Next(at)
	if err != nil {
		t.Fatalf("Next: %v", err)
	}
	if !next.IsZero() {
		t.Errorf("next once the moment passed = %v, want the zero time", next)
	}
}

func TestTriggerDefaultsToWarsaw(t *testing.T) {
	trigger := Trigger{Type: TriggerCron, Expr: "0 0 15 10 *"}
	location, err := trigger.Location()
	if err != nil {
		t.Fatalf("Location: %v", err)
	}
	if location.String() != DefaultTimezone {
		t.Errorf("location = %v, want %v", location, DefaultTimezone)
	}
}
