package metrics

import (
	"testing"

	"github.com/gregj77/GoWater/internal/models"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestObserveStatus(t *testing.T) {
	ObserveStatus(models.WaterTankStatus{
		Top:      models.SensorStatus{Temperature: 21.3},
		Bottom:   models.SensorStatus{Temperature: 20.1},
		Boiler:   models.BoilerOutput{OutputTemperature: 90},
		HeatPump: models.HeatPumpStatus{RelayOn: true},
	})

	if got := testutil.ToFloat64(topTemperature); got != 21.3 {
		t.Errorf("top temperature = %v, want 21.3", got)
	}
	if got := testutil.ToFloat64(bottomTemperature); got != 20.1 {
		t.Errorf("bottom temperature = %v, want 20.1", got)
	}
	if got := testutil.ToFloat64(heatPumpRelayOn); got != 1 {
		t.Errorf("heat pump relay = %v, want 1", got)
	}
}

func TestObserveRules(t *testing.T) {
	ObserveRules([]models.RuleStatus{
		{ID: 1, Name: "MIN_TEMPERATURE", IsActive: true, IsEnabled: true},
		{ID: 4, Name: "HOT_WATER_BOOST", IsActive: false, IsEnabled: false},
	})

	if got := testutil.ToFloat64(ruleActive.WithLabelValues("1", "MIN_TEMPERATURE")); got != 1 {
		t.Errorf("rule 1 active = %v, want 1", got)
	}
	if got := testutil.ToFloat64(ruleEnabled.WithLabelValues("1", "MIN_TEMPERATURE")); got != 1 {
		t.Errorf("rule 1 enabled = %v, want 1", got)
	}
	if got := testutil.ToFloat64(ruleActive.WithLabelValues("4", "HOT_WATER_BOOST")); got != 0 {
		t.Errorf("rule 4 active = %v, want 0", got)
	}
}

func TestObserveEnergy(t *testing.T) {
	ObserveEnergy(-700)

	if got := testutil.ToFloat64(currentPower); got != -700 {
		t.Errorf("current power = %v, want -700", got)
	}
}
