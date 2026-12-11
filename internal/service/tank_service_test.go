package service

import (
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/models"
)

func TestTankServiceConsumes(t *testing.T) {
	reader := NewStatusReader(nil)
	ts := NewTankService(reader)

	reader.status <- models.WaterTankStatus{
		Top: models.SensorStatus{Temperature: 21.3, Status: "LOW"},
	}
	reader.config <- models.WaterTankConfig{
		MinTemp: models.MinTempConfig{Trigger: 35, Target: 45},
	}
	reader.energy <- 150

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		status := ts.GetStatus()
		if status.Top.Temperature != 21.3 || ts.GetEnergy() != 150 {
			time.Sleep(time.Millisecond)
			continue
		}

		config := ts.GetConfig()
		if config.MinTemp.Trigger != 35 || config.MinTemp.Target != 45 {
			t.Fatalf("config = %+v", config)
		}
		if ts.GetEnergy() != 150 {
			t.Fatalf("energy = %d, want 150", ts.GetEnergy())
		}
		return
	}

	t.Fatal("cache not populated")
}

func TestTankServiceKeepsEnergyHistory(t *testing.T) {
	reader := NewStatusReader(nil)
	ts := NewTankService(reader)

	if got := ts.EnergyHistoryCapacity(); got != EnergyHistoryCapacity {
		t.Fatalf("capacity = %d, want %d", got, EnergyHistoryCapacity)
	}
	if got := ts.GetEnergyHistory(); len(got) != 0 {
		t.Fatalf("history = %+v, want empty", got)
	}

	reader.energy <- 480
	reader.energy <- -120
	reader.energy <- -250

	want := []int32{480, -120, -250}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		history := ts.GetEnergyHistory()
		if len(history) < len(want) {
			time.Sleep(time.Millisecond)
			continue
		}
		for i, watts := range want {
			if history[i].Watts != watts {
				t.Fatalf("history[%d].watts = %d, want %d", i, history[i].Watts, watts)
			}
		}
		if history[0].At.After(history[len(want)-1].At) {
			t.Fatalf("history is not chronological: %+v", history)
		}
		return
	}

	t.Fatalf("history not populated: %+v", ts.GetEnergyHistory())
}
