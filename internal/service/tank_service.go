package service

import (
	"sync"
	"time"

	"github.com/gregj77/GoWater/internal/metrics"
	"github.com/gregj77/GoWater/internal/models"
)

// TankService is the read-side cache of the water tank state. It consumes the
// channels published by StatusReader and exposes thread-safe snapshots.
type TankService struct {
	reader *StatusReader

	mu              sync.RWMutex
	status          models.WaterTankStatus
	rules           []models.RuleStatus
	config          models.WaterTankConfig
	energy          int32
	energyHistory   *energyHistory
	statusUpdatedAt time.Time
	rulesUpdatedAt  time.Time
	configUpdatedAt time.Time
	energyUpdatedAt time.Time
}

// NewTankService starts consuming the reader channels and returns the cache.
func NewTankService(reader *StatusReader) *TankService {
	ts := &TankService{reader: reader, energyHistory: newEnergyHistory(EnergyHistoryCapacity)}
	go ts.consumeStatus()
	go ts.consumeConfig()
	go ts.consumeEnergy()
	return ts
}

func (ts *TankService) consumeStatus() {
	for status := range ts.reader.Status {
		ts.mu.Lock()
		ts.status = status
		ts.statusUpdatedAt = time.Now()
		ts.mu.Unlock()
		metrics.ObserveStatus(status)
	}
}

func (ts *TankService) consumeConfig() {
	for config := range ts.reader.Config {
		ts.mu.Lock()
		ts.config = config
		ts.configUpdatedAt = time.Now()
		ts.mu.Unlock()
	}
}

func (ts *TankService) consumeEnergy() {
	for watts := range ts.reader.Energy {
		now := time.Now()
		ts.mu.Lock()
		ts.energy = watts
		ts.energyUpdatedAt = now
		ts.energyHistory.add(now, watts)
		ts.mu.Unlock()
		metrics.ObserveEnergy(watts)
	}
}

// GetStatus returns a snapshot of the cached tank status.
func (ts *TankService) GetStatus() models.WaterTankStatus {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.status
}

func (ts *TankService) StatusUpdatedAt() time.Time {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.statusUpdatedAt
}

// RulesSnapshot returns a copy of the cached rules together with the exact
// timestamp of that snapshot. It is used to avoid overwriting a fresher stream
// update with an optimistic write result.
func (ts *TankService) RulesSnapshot() ([]models.RuleStatus, time.Time) {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return append([]models.RuleStatus(nil), ts.rules...), ts.rulesUpdatedAt
}

// GetRules returns a copy of the cached merged rules.
func (ts *TankService) GetRules() []models.RuleStatus {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return append([]models.RuleStatus(nil), ts.rules...)
}

func (ts *TankService) RulesUpdatedAt() time.Time {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.rulesUpdatedAt
}

// GetConfig returns a snapshot of the cached configuration.
func (ts *TankService) GetConfig() models.WaterTankConfig {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.config
}

func (ts *TankService) ConfigUpdatedAt() time.Time {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.configUpdatedAt
}

func (ts *TankService) GetEnergy() int32 {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.energy
}

func (ts *TankService) EnergyUpdatedAt() time.Time {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.energyUpdatedAt
}

// GetEnergyHistory returns the buffered meter readings, oldest first. Each
// sample keeps its own timestamp, so a client can plot the real gaps instead of
// inventing evenly spaced points.
func (ts *TankService) GetEnergyHistory() []models.EnergySample {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.energyHistory.snapshot()
}

// EnergyHistoryCapacity returns how many readings the history keeps.
func (ts *TankService) EnergyHistoryCapacity() int {
	return ts.energyHistory.capacity()
}

func (ts *TankService) applyRuleEnabled(expectedUpdatedAt time.Time, name string, enabled bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.rulesUpdatedAt.IsZero() || !ts.rulesUpdatedAt.Equal(expectedUpdatedAt) {
		return
	}
	for i := range ts.rules {
		canonical := ts.rules[i].Name
		if spec, ok := models.LookupRule(canonical); ok {
			canonical = spec.Name
		}
		if canonical == name {
			ts.rules[i].IsEnabled = enabled
			if !enabled {
				ts.rules[i].IsActive = false
			}
			return
		}
	}
}

// applyRuleStarted marks a one-shot rule active immediately after a successful
// trigger. The next rules refresh/stream replaces this optimistic state.
func (ts *TankService) applyRuleStarted(name string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for i := range ts.rules {
		canonical := ts.rules[i].Name
		if spec, ok := models.LookupRule(canonical); ok {
			canonical = spec.Name
		}
		if canonical == name {
			ts.rules[i].IsEnabled = true
			ts.rules[i].IsActive = true
			return
		}
	}
}

func (ts *TankService) applyRuleStopped(name string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for i := range ts.rules {
		canonical := ts.rules[i].Name
		if spec, ok := models.LookupRule(canonical); ok {
			canonical = spec.Name
		}
		if canonical == name {
			ts.rules[i].IsEnabled = false
			ts.rules[i].IsActive = false
			return
		}
	}
}

// replaceRules installs a fresh rules snapshot read on demand.
func (ts *TankService) replaceRules(rules []models.RuleStatus, updatedAt time.Time) {
	copy := append([]models.RuleStatus(nil), rules...)
	ts.mu.Lock()
	ts.rules = copy
	ts.rulesUpdatedAt = updatedAt
	ts.mu.Unlock()
	metrics.ObserveRules(copy)
}

func (ts *TankService) applyConfigParam(expectedUpdatedAt time.Time, spec models.ConfigParamSpec, value int32) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.configUpdatedAt.IsZero() || !ts.configUpdatedAt.Equal(expectedUpdatedAt) {
		return
	}
	spec.Apply(&ts.config, value)
}

// replaceConfig installs a freshly read configuration snapshot.
func (ts *TankService) replaceConfig(config models.WaterTankConfig, updatedAt time.Time) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.config = config
	ts.configUpdatedAt = updatedAt
}

// LastUpdated returns the most recent cache mutation time.
func (ts *TankService) LastUpdated() time.Time {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return latest(ts.statusUpdatedAt, ts.rulesUpdatedAt, ts.configUpdatedAt, ts.energyUpdatedAt)
}

func latest(timestamps ...time.Time) time.Time {
	var latest time.Time
	for _, timestamp := range timestamps {
		if timestamp.After(latest) {
			latest = timestamp
		}
	}
	return latest
}
