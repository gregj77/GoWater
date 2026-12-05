package service

import (
	"sync"
	"time"

	"github.com/gregj77/GoWater/internal/models"
)

// TankService is the read-side cache of the water tank state. It consumes the
// channels published by StatusReader and exposes thread-safe snapshots.
type TankService struct {
	reader *StatusReader

	mu          sync.RWMutex
	status      models.WaterTankStatus
	rules       []models.RuleStatus
	config      models.WaterTankConfig
	lastUpdated time.Time
}

// NewTankService starts consuming the reader channels and returns the cache.
func NewTankService(reader *StatusReader) *TankService {
	ts := &TankService{reader: reader}
	go ts.consumeStatus()
	go ts.consumeRules()
	go ts.consumeConfig()
	return ts
}

func (ts *TankService) consumeStatus() {
	for status := range ts.reader.Status {
		ts.mu.Lock()
		ts.status = status
		ts.lastUpdated = time.Now()
		ts.mu.Unlock()
	}
}

func (ts *TankService) consumeRules() {
	for rules := range ts.reader.Rules {
		ts.mu.Lock()
		ts.rules = rules
		ts.lastUpdated = time.Now()
		ts.mu.Unlock()
	}
}

func (ts *TankService) consumeConfig() {
	for config := range ts.reader.Config {
		ts.mu.Lock()
		ts.config = config
		ts.lastUpdated = time.Now()
		ts.mu.Unlock()
	}
}

// GetStatus returns a snapshot of the cached tank status.
func (ts *TankService) GetStatus() models.WaterTankStatus {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.status
}

// GetRules returns a copy of the cached merged rules.
func (ts *TankService) GetRules() []models.RuleStatus {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return append([]models.RuleStatus(nil), ts.rules...)
}

// GetConfig returns a snapshot of the cached configuration.
func (ts *TankService) GetConfig() models.WaterTankConfig {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.config
}

// LastUpdated returns the time of the last cache mutation.
func (ts *TankService) LastUpdated() time.Time {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return ts.lastUpdated
}
