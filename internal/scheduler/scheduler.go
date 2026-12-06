package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/gregj77/GoWater/internal/metrics"
)

// maxFiresPerTick caps how many occurrences of one schedule are applied in a
// single evaluation window.
const maxFiresPerTick = 5

// maxActionRetries bounds how many consecutive ticks a failed action is retried
// before its occurrence is dropped (with a warning), so a brief adapter outage
// never silently swallows a schedule.
const maxActionRetries = 10

// Scheduler evaluates stored schedules on a fixed tick and applies due actions.
// Missed occurrences are not replayed: each tick only covers the window since
// the previous evaluation, so a restart never fires a backlog.
type Scheduler struct {
	store    *Store
	executor *Executor
	tick     time.Duration
	now      func() time.Time

	mu      sync.Mutex
	warned  map[string]bool
	pending map[string]*pendingFire
}

// pendingFire is an occurrence whose action failed and is being retried.
type pendingFire struct {
	at      time.Time
	attempt int
}

func New(store *Store, executor *Executor, tick time.Duration) *Scheduler {
	if tick <= 0 {
		tick = 30 * time.Second
	}
	return &Scheduler{
		store:    store,
		executor: executor,
		tick:     tick,
		now:      time.Now,
		warned:   map[string]bool{},
		pending:  map[string]*pendingFire{},
	}
}

// Run blocks until ctx is done, evaluating schedules every tick.
func (s *Scheduler) Run(ctx context.Context) {
	slog.Info("scheduler started", "dir", s.store.Dir(), "tick", s.tick)

	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()

	last := s.now()
	for {
		select {
		case <-ctx.Done():
			slog.Info("scheduler stopping")
			return
		case now := <-ticker.C:
			s.Evaluate(ctx, last, now)
			last = now
		}
	}
}

// Evaluate applies every schedule that became due in the window (from, to].
func (s *Scheduler) Evaluate(ctx context.Context, from, to time.Time) {
	schedules, err := s.store.List()
	if err != nil {
		slog.Warn("cannot read schedules", "error", err)
		return
	}
	for _, schedule := range schedules {
		s.runDue(ctx, schedule, from, to)
	}
}

func (s *Scheduler) runDue(ctx context.Context, schedule Schedule, from, to time.Time) {
	// A previously failed occurrence is retried before anything else.
	if s.retryPending(ctx, schedule) {
		return
	}

	cursor := from
	changed := false

	for fires := 0; fires < maxFiresPerTick; fires++ {
		next, err := schedule.Trigger.Next(cursor)
		if err != nil {
			// A hand-edited file can carry a broken expression; warn once, not
			// on every tick.
			s.warnOnce("invalid:"+schedule.ID, "invalid schedule trigger", "id", schedule.ID, "error", err)
			break
		}
		if next.IsZero() || next.After(to) {
			break
		}
		if err := s.fire(ctx, schedule, next); err != nil {
			// Park the occurrence so the following ticks retry it.
			s.park(schedule.ID, next)
			break
		}

		ran := next
		schedule.LastRun = &ran
		changed = true
		cursor = next

		// A one-shot fires once: after its instant, Next reports the zero time.
		if schedule.Trigger.Type == TriggerOnce {
			break
		}
	}

	if changed {
		if err := s.store.Save(schedule); err != nil {
			slog.Warn("cannot persist schedule state", "id", schedule.ID, "error", err)
		}
	}

	s.warnIfMissedOneShot(schedule, to)
}

// fire applies one occurrence of a schedule's action and records the metrics.
func (s *Scheduler) fire(ctx context.Context, schedule Schedule, at time.Time) error {
	if err := s.executor.Execute(ctx, schedule.Action); err != nil {
		metrics.ObserveSchedulerResult(schedule.Action.Rule, err)
		slog.Warn("scheduled action failed; will retry",
			"id", schedule.ID, "rule", schedule.Action.Rule, "error", err)
		return err
	}
	metrics.ObserveSchedulerResult(schedule.Action.Rule, nil)
	slog.Info("scheduled action executed",
		"id", schedule.ID, "rule", schedule.Action.Rule,
		"enabled", schedule.Action.Enabled, "firedAt", at)
	return nil
}

// park remembers an occurrence whose action failed, so the next ticks retry it.
func (s *Scheduler) park(id string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entry, ok := s.pending[id]
	if !ok {
		entry = &pendingFire{at: at}
		s.pending[id] = entry
	}
	entry.attempt++
}

// retryPending retries a parked occurrence and reports whether the schedule was
// handled (so the caller skips its normal evaluation for this tick).
func (s *Scheduler) retryPending(ctx context.Context, schedule Schedule) bool {
	s.mu.Lock()
	entry, ok := s.pending[schedule.ID]
	if ok && entry.attempt >= maxActionRetries {
		delete(s.pending, schedule.ID)
		s.mu.Unlock()
		slog.Warn("giving up on a scheduled action that keeps failing",
			"id", schedule.ID, "at", entry.at, "attempts", entry.attempt)
		return false
	}
	s.mu.Unlock()
	if !ok {
		return false
	}

	if err := s.fire(ctx, schedule, entry.at); err != nil {
		s.park(schedule.ID, entry.at)
		return true
	}

	s.mu.Lock()
	delete(s.pending, schedule.ID)
	s.mu.Unlock()

	ran := entry.at
	schedule.LastRun = &ran
	if err := s.store.Save(schedule); err != nil {
		slog.Warn("cannot persist schedule state", "id", schedule.ID, "error", err)
	}
	return true
}

// warnOnce logs at WARN level at most once per process for a given key (schedule
// ids never contain a colon, so prefixed keys cannot collide with them).
func (s *Scheduler) warnOnce(key, message string, args ...any) {
	s.mu.Lock()
	seen := s.warned[key]
	s.warned[key] = true
	s.mu.Unlock()
	if seen {
		return
	}
	slog.Warn(message, args...)
}

// warnIfMissedOneShot reports - once per process - a one-shot whose moment
// passed while GoWater was offline. The run is never replayed, and because a
// schedule has no enabled flag there is nothing to disarm.
func (s *Scheduler) warnIfMissedOneShot(schedule Schedule, to time.Time) {
	if schedule.Trigger.Type != TriggerOnce || schedule.LastRun != nil {
		return
	}
	at, err := schedule.Trigger.OnceAt()
	if err != nil || at.After(to) {
		return
	}

	s.mu.Lock()
	alreadyWarned := s.warned[schedule.ID]
	_, retrying := s.pending[schedule.ID]
	if !alreadyWarned && !retrying {
		s.warned[schedule.ID] = true
	}
	s.mu.Unlock()
	if alreadyWarned || retrying {
		return
	}
	slog.Warn("one-shot schedule missed; it will not run", "id", schedule.ID, "at", at)
}
