package service

import (
	"context"
	"testing"
)

func TestCommanderSetBoilerLeavesLiveOutputUntouched(t *testing.T) {
	cache := populatedTank()
	commander := NewTankCommander(&fakeCommandClient{}, cache)

	if err := commander.SetBoiler(context.Background(), "REQUEST_55_CELSIUS"); err != nil {
		t.Fatalf("SetBoiler: %v", err)
	}

	if got := cache.GetStatus().Boiler.OutputTemperature; got != 90 {
		t.Fatalf("live boiler output = %v, want untouched 90", got)
	}
}
