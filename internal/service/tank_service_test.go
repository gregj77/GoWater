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
	reader.rules <- []models.RuleStatus{
		{ID: 1, Name: "MIN_TEMPERATURE", IsActive: true, IsEnabled: true},
	}
	reader.config <- models.WaterTankConfig{
		MinTemp: models.MinTempConfig{Trigger: 35, Target: 45},
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		status := ts.GetStatus()
		if status.Top.Temperature != 21.3 {
			time.Sleep(time.Millisecond)
			continue
		}

		rules := ts.GetRules()
		if len(rules) != 1 || rules[0].Name != "MIN_TEMPERATURE" {
			t.Fatalf("rules = %+v", rules)
		}
		config := ts.GetConfig()
		if config.MinTemp.Trigger != 35 || config.MinTemp.Target != 45 {
			t.Fatalf("config = %+v", config)
		}
		return
	}

	t.Fatal("cache not populated")
}
