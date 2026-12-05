package service

import (
	"context"
	"testing"
	"time"
)

func TestCommanderDiscardsOptimisticUpdateAfterFresherRead(t *testing.T) {
	cache := populatedTank()
	client := &fakeCommandClient{}

	client.setHeatPump = func(bool) error {
		cache.mu.Lock()
		cache.status.HeatPump.RelayOn = false
		cache.statusUpdatedAt = time.Now().Add(time.Second)
		cache.mu.Unlock()
		return nil
	}

	commander := NewTankCommander(client, cache)
	if err := commander.SetHeatPump(context.Background(), true); err != nil {
		t.Fatalf("SetHeatPump: %v", err)
	}

	if cache.GetStatus().HeatPump.RelayOn {
		t.Fatal("optimistic write overwrote a fresher stream read")
	}
}
