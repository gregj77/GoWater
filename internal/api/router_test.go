package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
)

type fakeTank struct {
	status   models.WaterTankStatus
	statusAt time.Time
	rules    []models.RuleStatus
	rulesAt  time.Time
	config   models.WaterTankConfig
	configAt time.Time
	energy   int32
	energyAt time.Time
}

func (f *fakeTank) GetStatus() models.WaterTankStatus { return f.status }
func (f *fakeTank) StatusUpdatedAt() time.Time        { return f.statusAt }
func (f *fakeTank) GetRules() []models.RuleStatus     { return f.rules }
func (f *fakeTank) RulesUpdatedAt() time.Time         { return f.rulesAt }
func (f *fakeTank) GetConfig() models.WaterTankConfig { return f.config }
func (f *fakeTank) ConfigUpdatedAt() time.Time        { return f.configAt }
func (f *fakeTank) GetEnergy() int32                  { return f.energy }
func (f *fakeTank) EnergyUpdatedAt() time.Time        { return f.energyAt }

type fakeWriter struct {
	setBoiler      func(string) error
	setHeatPump    func(bool) error
	setRuleEnabled func(string, bool) error
	writeConfig    func(string, string, int32) error
	resetConfig    func(int32) error
	notifyEnergy   func(int32) error
}

func (f *fakeWriter) SetBoiler(_ context.Context, setpoint string) error {
	if f.setBoiler != nil {
		return f.setBoiler(setpoint)
	}
	return nil
}

func (f *fakeWriter) SetHeatPump(_ context.Context, on bool) error {
	if f.setHeatPump != nil {
		return f.setHeatPump(on)
	}
	return nil
}

func (f *fakeWriter) SetRuleEnabled(_ context.Context, name string, enabled bool) error {
	if f.setRuleEnabled != nil {
		return f.setRuleEnabled(name, enabled)
	}
	return nil
}

func (f *fakeWriter) WriteConfig(_ context.Context, group, param string, value int32) error {
	if f.writeConfig != nil {
		return f.writeConfig(group, param, value)
	}
	return nil
}

func (f *fakeWriter) ResetConfig(_ context.Context, mask int32) error {
	if f.resetConfig != nil {
		return f.resetConfig(mask)
	}
	return nil
}

func (f *fakeWriter) NotifyEnergy(_ context.Context, watts int32) error {
	if f.notifyEnergy != nil {
		return f.notifyEnergy(watts)
	}
	return nil
}

func testIntervals() config.ReadIntervals {
	return config.ReadIntervals{
		Status: 60 * time.Second,
		Energy: 45 * time.Second,
		Rules:  600 * time.Second,
		Config: 600 * time.Second,
	}
}

func TestRouterStatus(t *testing.T) {
	now := time.Now()
	tank := &fakeTank{
		status: models.WaterTankStatus{
			Top:      models.SensorStatus{Temperature: 21.3, Status: "LOW"},
			Bottom:   models.SensorStatus{Temperature: 20.1, Status: "LOW"},
			Boiler:   models.BoilerOutput{OutputTemperature: 90},
			HeatPump: models.HeatPumpStatus{RelayOn: true},
		},
		statusAt: now.Add(-10 * time.Second),
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/watertank/status", nil)
	router := NewRouter(tank, &fakeWriter{}, testIntervals(), now)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var response struct {
		Top      models.SensorStatus   `json:"top"`
		HeatPump models.HeatPumpStatus `json:"heatPump"`
		Meta     Meta                  `json:"meta"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Top.Temperature != 21.3 || response.Top.Status != "LOW" {
		t.Errorf("top = %+v", response.Top)
	}
	if !response.HeatPump.RelayOn {
		t.Error("heat pump relay is off")
	}
	if response.Meta.Freshness != "fresh" {
		t.Errorf("freshness = %q, want fresh", response.Meta.Freshness)
	}
	if response.Meta.UpdatedAt == nil {
		t.Error("updatedAt is missing")
	}
}

func TestRouterEnergy(t *testing.T) {
	now := time.Now()
	tank := &fakeTank{energy: 150, energyAt: now.Add(-time.Minute)}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/energy/current", nil)
	router := NewRouter(tank, &fakeWriter{}, testIntervals(), now)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var response struct {
		Watts int32 `json:"watts"`
		Meta  Meta  `json:"meta"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Watts != 150 {
		t.Errorf("watts = %d, want 150", response.Watts)
	}
	if response.Meta.Freshness != "delayed" {
		t.Errorf("freshness = %q, want delayed", response.Meta.Freshness)
	}
}

func TestRouterEmptyCache(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/watertank/status", nil)
	router := NewRouter(&fakeTank{}, &fakeWriter{}, testIntervals(), time.Now())
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q, want application/problem+json", got)
	}

	var problem Problem
	if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if problem.Status != http.StatusServiceUnavailable {
		t.Errorf("problem status = %d, want 503", problem.Status)
	}
}
