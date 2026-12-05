package service

import (
	"context"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/models"
)

func TestCommanderHeatPumpOverlayMasksStaleStatus(t *testing.T) {
	cache := populatedTank()
	commander := NewTankCommander(&fakeCommandClient{}, cache)

	if err := commander.SetHeatPump(context.Background(), true); err != nil {
		t.Fatalf("SetHeatPump: %v", err)
	}
	if !cache.GetStatus().HeatPump.RelayOn {
		t.Fatal("heat pump command was not applied optimistically")
	}

	stale := models.WaterTankStatus{HeatPump: models.HeatPumpStatus{RelayOn: false}}
	cache.mu.Lock()
	cache.applyHeatPumpOverlayLocked(&stale)
	cache.mu.Unlock()
	if !stale.HeatPump.RelayOn {
		t.Fatal("stale status read was not masked by the command overlay")
	}

	cache.mu.Lock()
	cache.heatPumpOverrideUntil = time.Now().Add(-time.Second)
	afterExpiry := models.WaterTankStatus{HeatPump: models.HeatPumpStatus{RelayOn: false}}
	cache.applyHeatPumpOverlayLocked(&afterExpiry)
	cache.mu.Unlock()
	if afterExpiry.HeatPump.RelayOn {
		t.Fatal("overlay must stop masking after expiry")
	}
}
