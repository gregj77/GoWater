package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
	"github.com/gregj77/GoWater/internal/service"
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
	history  []models.EnergySample
	historyC int
}

func (f *fakeTank) GetStatus() models.WaterTankStatus { return f.status }
func (f *fakeTank) StatusUpdatedAt() time.Time        { return f.statusAt }
func (f *fakeTank) GetRules() []models.RuleStatus     { return f.rules }
func (f *fakeTank) RulesUpdatedAt() time.Time         { return f.rulesAt }
func (f *fakeTank) GetConfig() models.WaterTankConfig { return f.config }
func (f *fakeTank) ConfigUpdatedAt() time.Time        { return f.configAt }
func (f *fakeTank) GetEnergy() int32                  { return f.energy }
func (f *fakeTank) EnergyUpdatedAt() time.Time        { return f.energyAt }
func (f *fakeTank) GetEnergyHistory() []models.EnergySample {
	return f.history
}

func (f *fakeTank) EnergyHistoryCapacity() int {
	if f.historyC > 0 {
		return f.historyC
	}
	return service.EnergyHistoryCapacity
}

type fakeWriter struct {
	setRuleEnabled func(string, bool) error
	writeConfig    func(string, string, int32) error
	resetConfig    func(int32) error
	notifyEnergy   func(int32) error
	refreshRules   func() ([]models.RuleStatus, error)
	applyDebug     func(int32, bool) error
	releaseDebug   func() error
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

func (f *fakeWriter) RefreshRules(context.Context) ([]models.RuleStatus, error) {
	if f.refreshRules != nil {
		return f.refreshRules()
	}
	return nil, nil
}

func (f *fakeWriter) ApplyDebugOverride(_ context.Context, potStep int32, relay bool) error {
	if f.applyDebug != nil {
		return f.applyDebug(potStep, relay)
	}
	return nil
}

func (f *fakeWriter) ReleaseDebugOverride(context.Context) error {
	if f.releaseDebug != nil {
		return f.releaseDebug()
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
			Top:             models.SensorStatus{Temperature: 21.3, Status: "LOW"},
			Bottom:          models.SensorStatus{Temperature: 20.1, Status: "LOW"},
			HeatPump:        models.HeatPumpStatus{RelayOn: true, RequestCount: 1},
			Boiler:          models.BoilerStatus{Setpoint: 90, GivenToBoiler: 55},
			HeatingProgress: 10,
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

func TestRouterEnergyHistory(t *testing.T) {
	now := time.Now()
	tank := &fakeTank{
		energy:   -250,
		energyAt: now.Add(-5 * time.Second),
		history: []models.EnergySample{
			{At: now.Add(-90 * time.Second), Watts: 480},
			{At: now.Add(-45 * time.Second), Watts: -120},
			{At: now.Add(-time.Second), Watts: -250},
		},
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/energy/history", nil)
	router := NewRouter(tank, &fakeWriter{}, testIntervals(), now)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var response struct {
		Points   []models.EnergySample `json:"points"`
		Capacity int                   `json:"capacity"`
		Meta     Meta                  `json:"meta"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Points) != 3 {
		t.Fatalf("points = %d, want 3", len(response.Points))
	}
	if response.Points[0].Watts != 480 || response.Points[2].Watts != -250 {
		t.Errorf("points = %+v", response.Points)
	}
	if !response.Points[0].At.Before(response.Points[2].At) {
		t.Errorf("points are not in chronological order: %+v", response.Points)
	}
	if response.Capacity != service.EnergyHistoryCapacity {
		t.Errorf("capacity = %d, want %d", response.Capacity, service.EnergyHistoryCapacity)
	}
	if response.Meta.Freshness != "fresh" {
		t.Errorf("freshness = %q, want fresh", response.Meta.Freshness)
	}
}

func TestRouterEnergyHistoryWithoutPoints(t *testing.T) {
	now := time.Now()
	tank := &fakeTank{energy: 0, energyAt: now}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/energy/history", nil)
	router := NewRouter(tank, &fakeWriter{}, testIntervals(), now)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if body := recorder.Body.String(); !strings.Contains(body, `"points":[]`) {
		t.Errorf("body = %s, want an empty JSON array", body)
	}
}

func TestRouterEnergyHistoryEmptyCache(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/energy/history", nil)
	router := NewRouter(&fakeTank{}, &fakeWriter{}, testIntervals(), time.Now())
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q, want application/problem+json", got)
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

func TestRouterRules(t *testing.T) {
	now := time.Now()
	writer := &fakeWriter{refreshRules: func() ([]models.RuleStatus, error) {
		return []models.RuleStatus{
			{ID: 1, Name: "MIN_TEMPERATURE", IsActive: true, IsEnabled: true, State: models.RuleStateRunning},
			{ID: 8, Name: "LEGIONELLA", State: models.RuleStateDisabled},
		}, nil
	}}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/watertank/rules", nil)
	NewRouter(&fakeTank{}, writer, testIntervals(), now).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}

	var response struct {
		Rules []models.RuleStatus `json:"rules"`
		Meta  Meta                `json:"meta"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Rules) != 2 {
		t.Fatalf("rules = %d, want 2", len(response.Rules))
	}
	if response.Rules[0].State != models.RuleStateRunning || response.Rules[1].State != models.RuleStateDisabled {
		t.Errorf("states = %+v", response.Rules)
	}
	if response.Meta.Freshness != "fresh" {
		t.Errorf("freshness = %q, want fresh", response.Meta.Freshness)
	}
}

func TestRouterRulesMapsUpstreamError(t *testing.T) {
	writer := &fakeWriter{refreshRules: func() ([]models.RuleStatus, error) {
		return nil, service.ErrUpstreamTimeout
	}}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/watertank/rules", nil)
	NewRouter(&fakeTank{}, writer, testIntervals(), time.Now()).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want 504", recorder.Code)
	}
}
