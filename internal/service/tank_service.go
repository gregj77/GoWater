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
	statusUpdatedAt time.Time
	rulesUpdatedAt  time.Time
	configUpdatedAt time.Time
	energyUpdatedAt time.Time
}

// NewTankService starts consuming the reader channels and returns the cache.
func NewTankService(reader *StatusReader) *TankService {
	ts := &TankService{reader: reader}
	go ts.consumeStatus()
	go ts.consumeRules()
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

func (ts *TankService) consumeRules() {
	for rules := range ts.reader.Rules {
		ts.mu.Lock()
		ts.rules = rules
		ts.rulesUpdatedAt = time.Now()
		ts.mu.Unlock()
		metrics.ObserveRules(rules)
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
		ts.mu.Lock()
		ts.energy = watts
		ts.energyUpdatedAt = time.Now()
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
