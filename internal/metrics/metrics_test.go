package metrics

import (
	"testing"

	"github.com/gregj77/GoWater/internal/models"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestObserveStatus(t *testing.T) {
	ObserveStatus(models.WaterTankStatus{
		Top:             models.SensorStatus{Temperature: 21.3},
		Bottom:          models.SensorStatus{Temperature: 20.1},
		HeatPump:        models.HeatPumpStatus{RelayOn: true, RequestCount: 3},
		Boiler:          models.BoilerStatus{Setpoint: 65, GivenToBoiler: 55},
		HeatingProgress: 42,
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
	if got := testutil.ToFloat64(heatPumpRequestCount); got != 3 {
		t.Errorf("heat pump request count = %v, want 3", got)
	}
	if got := testutil.ToFloat64(boilerSetpoint); got != 65 {
		t.Errorf("boiler setpoint = %v, want 65", got)
	}
	if got := testutil.ToFloat64(boilerGivenTemperature); got != 55 {
		t.Errorf("boiler given temperature = %v, want 55", got)
	}
	if got := testutil.ToFloat64(heatingProgress); got != 42 {
		t.Errorf("heating progress = %v, want 42", got)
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
