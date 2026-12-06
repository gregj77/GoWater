package scheduler

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type ruleCall struct {
	name    string
	enabled bool
}

type fakeRuleSetter struct {
	calls []ruleCall
	err   error
}

func (f *fakeRuleSetter) SetRuleEnabled(_ context.Context, name string, enabled bool) error {
	f.calls = append(f.calls, ruleCall{name: name, enabled: enabled})
	return f.err
}

func newTestScheduler(t *testing.T, setter *fakeRuleSetter, schedules ...Schedule) (*Scheduler, *Store) {
	t.Helper()
	store := NewStore(t.TempDir())
	for _, schedule := range schedules {
		if err := store.Save(schedule); err != nil {
			t.Fatalf("Save(%s): %v", schedule.ID, err)
		}
	}
	return New(store, NewExecutor(setter), time.Minute), store
}

func TestSchedulerFiresDueCronOnce(t *testing.T) {
	setter := &fakeRuleSetter{}
	schedule := Schedule{
		ID:      "boost",
		Name:    "Boost",
		Trigger: Trigger{Type: TriggerCron, Expr: "0 18 * * *", Timezone: "Europe/Warsaw"},
		Action:  Action{Type: ActionSetRule, Rule: "HOT_WATER_BOOST", Enabled: true},
	}
	runner, _ := newTestScheduler(t, setter, schedule)
	location := mustLocation(t, "Europe/Warsaw")

	from := time.Date(2026, 3, 14, 17, 59, 0, 0, location)
	to := time.Date(2026, 3, 14, 18, 0, 5, 0, location)
	runner.Evaluate(context.Background(), from, to)

	if len(setter.calls) != 1 {
		t.Fatalf("calls = %+v, want exactly one", setter.calls)
	}
	if setter.calls[0] != (ruleCall{name: "HOT_WATER_BOOST", enabled: true}) {
		t.Errorf("call = %+v", setter.calls[0])
	}

	// The next window already moved past the occurrence: no second run.
	runner.Evaluate(context.Background(), to, to.Add(time.Minute))
	if len(setter.calls) != 1 {
		t.Errorf("calls after the window advanced = %+v, want still one", setter.calls)
	}
}

func TestSchedulerFiresEveryOccurrenceInWindow(t *testing.T) {
	setter := &fakeRuleSetter{}
	schedule := Schedule{
		ID:      "hourly",
		Name:    "Hourly",
		Trigger: Trigger{Type: TriggerCron, Expr: "0 * * * *", Timezone: "UTC"},
		Action:  Action{Type: ActionSetRule, Rule: "LEGIONELLA", Enabled: true},
	}
	runner, _ := newTestScheduler(t, setter, schedule)

	from := time.Date(2026, 3, 14, 0, 0, 1, 0, time.UTC)
	to := time.Date(2026, 3, 14, 3, 30, 0, 0, time.UTC)
	runner.Evaluate(context.Background(), from, to)

	if len(setter.calls) != 3 {
		t.Fatalf("calls = %d, want 3 occurrences (01:00, 02:00, 03:00 UTC)", len(setter.calls))
	}
}

func TestSchedulerFiresOneShotOnlyOnce(t *testing.T) {
	setter := &fakeRuleSetter{}
	at := time.Date(2026, 3, 14, 18, 0, 0, 0, time.UTC)
	schedule := Schedule{
		ID:      "once",
		Name:    "One shot",
		Trigger: Trigger{Type: TriggerOnce, At: at.Format(time.RFC3339)},
		Action:  Action{Type: ActionSetRule, Rule: "HOT_WATER_BOOST", Enabled: true},
	}
	runner, store := newTestScheduler(t, setter, schedule)

	runner.Evaluate(context.Background(), at.Add(-time.Minute), at.Add(time.Second))
	if len(setter.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(setter.calls))
	}

	persisted, err := store.Get("once")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if persisted.LastRun == nil || !persisted.LastRun.Equal(at) {
		t.Errorf("lastRun = %v, want %v", persisted.LastRun, at)
	}

	// A one-shot never fires again: its instant stays in the past.
	runner.Evaluate(context.Background(), at.Add(time.Hour), at.Add(2*time.Hour))
	if len(setter.calls) != 1 {
		t.Errorf("calls after the one-shot ran = %d, want 1", len(setter.calls))
	}
}

func TestSchedulerNeverFiresMissedOneShot(t *testing.T) {
	setter := &fakeRuleSetter{}
	at := time.Date(2026, 3, 14, 18, 0, 0, 0, time.UTC)
	schedule := Schedule{
		ID:      "once",
		Name:    "One shot",
		Trigger: Trigger{Type: TriggerOnce, At: at.Format(time.RFC3339)},
		Action:  Action{Type: ActionSetRule, Rule: "HOT_WATER_BOOST", Enabled: true},
	}
	runner, store := newTestScheduler(t, setter, schedule)

	// The service starts long after the moment: the run is skipped, not replayed.
	runner.Evaluate(context.Background(), at.Add(2*time.Hour), at.Add(2*time.Hour+time.Minute))
	if len(setter.calls) != 0 {
		t.Fatalf("calls = %d, want 0", len(setter.calls))
	}

	persisted, err := store.Get("once")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if persisted.LastRun != nil {
		t.Errorf("lastRun = %v, want nil for a missed one-shot", persisted.LastRun)
	}
}

func TestSchedulerIgnoresInvalidTrigger(t *testing.T) {
	setter := &fakeRuleSetter{}
	schedule := Schedule{
		ID:      "broken",
		Name:    "Broken",
		Trigger: Trigger{Type: TriggerCron, Expr: "not a cron", Timezone: "UTC"},
		Action:  Action{Type: ActionSetRule, Rule: "MIN_TEMPERATURE", Enabled: true},
	}
	runner, _ := newTestScheduler(t, setter, schedule)

	runner.Evaluate(context.Background(),
		time.Date(2026, 3, 14, 0, 0, 1, 0, time.UTC),
		time.Date(2026, 3, 14, 5, 0, 0, 0, time.UTC))

	if len(setter.calls) != 0 {
		t.Fatalf("calls = %+v, want none for an invalid expression", setter.calls)
	}
}

func TestSchedulerWarnsOnceForInvalidTrigger(t *testing.T) {
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	setter := &fakeRuleSetter{}
	schedule := Schedule{
		ID:      "broken",
		Name:    "Broken",
		Trigger: Trigger{Type: TriggerCron, Expr: "not a cron", Timezone: "UTC"},
		Action:  Action{Type: ActionSetRule, Rule: "MIN_TEMPERATURE", Enabled: true},
	}
	runner, _ := newTestScheduler(t, setter, schedule)

	cursor := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
	for tick := 0; tick < 5; tick++ {
		next := cursor.Add(time.Minute)
		runner.Evaluate(context.Background(), cursor, next)
		cursor = next
	}

	if got := strings.Count(buffer.String(), "invalid schedule trigger"); got != 1 {
		t.Errorf("invalid-trigger warnings = %d, want 1 (no per-tick spam):\n%s", got, buffer.String())
	}
}

func TestSchedulerActionFailureIsNotRecordedAsRun(t *testing.T) {
	setter := &fakeRuleSetter{err: errors.New("adapter rejected")}
	schedule := Schedule{
		ID:      "hourly",
		Name:    "Hourly",
		Trigger: Trigger{Type: TriggerCron, Expr: "0 * * * *", Timezone: "UTC"},
		Action:  Action{Type: ActionSetRule, Rule: "MIN_TEMPERATURE", Enabled: true},
	}
	runner, store := newTestScheduler(t, setter, schedule)

	runner.Evaluate(context.Background(),
		time.Date(2026, 3, 14, 0, 0, 1, 0, time.UTC),
		time.Date(2026, 3, 14, 1, 30, 0, 0, time.UTC))

	if len(setter.calls) != 1 {
		t.Fatalf("calls = %d, want 1 attempt", len(setter.calls))
	}
	persisted, err := store.Get("hourly")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if persisted.LastRun != nil {
		t.Errorf("lastRun = %v, want nil after a failed action", persisted.LastRun)
	}
}

func TestSchedulerRetriesFailedAction(t *testing.T) {
	setter := &fakeRuleSetter{err: errors.New("adapter down")}
	at := time.Date(2026, 3, 14, 18, 0, 0, 0, time.UTC)
	schedule := Schedule{
		ID:      "once",
		Name:    "One shot",
		Trigger: Trigger{Type: TriggerOnce, At: at.Format(time.RFC3339)},
		Action:  Action{Type: ActionSetRule, Rule: "HOT_WATER_BOOST", Enabled: true},
	}
	runner, store := newTestScheduler(t, setter, schedule)

	// The occurrence fails: nothing is recorded yet.
	runner.Evaluate(context.Background(), at.Add(-time.Minute), at.Add(time.Second))
	if len(setter.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(setter.calls))
	}

	// The adapter recovers: the next tick retries the same occurrence.
	setter.err = nil
	runner.Evaluate(context.Background(), at.Add(time.Minute), at.Add(2*time.Minute))
	if len(setter.calls) != 2 {
		t.Fatalf("calls = %d, want 2 (one retry)", len(setter.calls))
	}

	persisted, err := store.Get("once")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if persisted.LastRun == nil || !persisted.LastRun.Equal(at) {
		t.Errorf("lastRun = %v, want the original occurrence %v", persisted.LastRun, at)
	}

	// Once it succeeded it is not retried again.
	runner.Evaluate(context.Background(), at.Add(2*time.Minute), at.Add(3*time.Minute))
	if len(setter.calls) != 2 {
		t.Errorf("calls after the retry succeeded = %d, want 2", len(setter.calls))
	}
}

func TestSchedulerGivesUpOnPersistentFailure(t *testing.T) {
	setter := &fakeRuleSetter{err: errors.New("adapter down")}
	at := time.Date(2026, 3, 14, 18, 0, 0, 0, time.UTC)
	schedule := Schedule{
		ID:      "once",
		Name:    "One shot",
		Trigger: Trigger{Type: TriggerOnce, At: at.Format(time.RFC3339)},
		Action:  Action{Type: ActionSetRule, Rule: "HOT_WATER_BOOST", Enabled: true},
	}
	runner, _ := newTestScheduler(t, setter, schedule)

	cursor := at.Add(-time.Minute)
	for tick := 0; tick < maxActionRetries+3; tick++ {
		next := cursor.Add(time.Minute)
		runner.Evaluate(context.Background(), cursor, next)
		cursor = next
	}

	if len(setter.calls) != maxActionRetries {
		t.Errorf("attempts = %d, want %d before giving up", len(setter.calls), maxActionRetries)
	}
}

func TestExecutorRejectsUnknownAction(t *testing.T) {
	executor := NewExecutor(&fakeRuleSetter{})
	if err := executor.Execute(context.Background(), Action{Type: "explode"}); !errors.Is(err, ErrUnknownAction) {
		t.Errorf("Execute = %v, want ErrUnknownAction", err)
	}
}
