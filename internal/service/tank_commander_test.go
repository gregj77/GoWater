package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	grpcclient "github.com/gregj77/GoWater/internal/grpc"
	"github.com/gregj77/GoWater/internal/models"
)

type fakeCommandClient struct {
	grpcclient.Client

	setBoiler   func(string) error
	setHeatPump func(bool) error
	setRules    func([]string) error
	writeConfig func(string, int32) error
	resetConfig func(int32) error
	notify      func(int32) error
	getConfig   func() (*models.WaterTankConfig, error)
}

func (f *fakeCommandClient) SetBoiler(_ context.Context, setpoint string) error {
	if f.setBoiler != nil {
		return f.setBoiler(setpoint)
	}
	return nil
}

func (f *fakeCommandClient) SetHeatPump(_ context.Context, on bool) error {
	if f.setHeatPump != nil {
		return f.setHeatPump(on)
	}
	return nil
}

func (f *fakeCommandClient) SetRules(_ context.Context, rules []string) error {
	if f.setRules != nil {
		return f.setRules(rules)
	}
	return nil
}

func (f *fakeCommandClient) WriteConfig(_ context.Context, name string, value int32) error {
	if f.writeConfig != nil {
		return f.writeConfig(name, value)
	}
	return nil
}

func (f *fakeCommandClient) ResetConfig(_ context.Context, mask int32) error {
	if f.resetConfig != nil {
		return f.resetConfig(mask)
	}
	return nil
}

func (f *fakeCommandClient) NotifyEnergy(_ context.Context, watts int32) error {
	if f.notify != nil {
		return f.notify(watts)
	}
	return nil
}

func (f *fakeCommandClient) GetConfig(_ context.Context) (*models.WaterTankConfig, error) {
	if f.getConfig != nil {
		return f.getConfig()
	}
	return &models.WaterTankConfig{}, nil
}

func populatedTank() *TankService {
	now := time.Now()
	return &TankService{
		status: models.WaterTankStatus{
			Boiler:   models.BoilerOutput{OutputTemperature: 90},
			HeatPump: models.HeatPumpStatus{RelayOn: false},
		},
		statusUpdatedAt: now,
		rules: []models.RuleStatus{
			{ID: 1, Name: "MIN_TEMPERATURE", IsEnabled: true},
			{ID: 2, Name: "HIGH_PRODUCTION_YIELD", IsEnabled: false},
			{ID: 4, Name: "HOT_WATER_BOOST", IsEnabled: false},
			{ID: 8, Name: "LEGIONELLA", IsEnabled: false},
			{ID: 16, Name: "LOW_TEMPERATURE_BOOST", IsEnabled: false},
			{ID: 16384, Name: "HEAT_PUMP_CONTROL", IsEnabled: true},
			{ID: 32768, Name: "BOILER_CONTROL", IsEnabled: true},
		},
		rulesUpdatedAt: now,
		config: models.WaterTankConfig{
			MinTemp: models.MinTempConfig{Trigger: 35, Target: 45},
		},
		configUpdatedAt: now,
	}
}

func TestCommanderSetBoilerDoesNotOverwriteLiveOutput(t *testing.T) {
	var got string
	client := &fakeCommandClient{setBoiler: func(setpoint string) error {
		got = setpoint
		return nil
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.SetBoiler(context.Background(), "request_55_celsius"); err != nil {
		t.Fatalf("SetBoiler: %v", err)
	}
	if got != "REQUEST_55_CELSIUS" {
		t.Errorf("setpoint = %q, want canonical name", got)
	}
	if temperature := cache.GetStatus().Boiler.OutputTemperature; temperature != 90 {
		t.Errorf("cached live boiler output = %v, want untouched 90", temperature)
	}
}

func TestCommanderSetBoilerRejectsUnknownSetpoint(t *testing.T) {
	commander := NewTankCommander(&fakeCommandClient{}, populatedTank())

	err := commander.SetBoiler(context.Background(), "REQUEST_99_CELSIUS")
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(validation.Errors) != 1 || validation.Errors[0].Field != "setpoint" {
		t.Errorf("validation = %+v", validation.Errors)
	}
}

func TestCommanderSetHeatPumpUpdatesCache(t *testing.T) {
	var got bool
	client := &fakeCommandClient{setHeatPump: func(on bool) error {
		got = on
		return nil
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.SetHeatPump(context.Background(), true); err != nil {
		t.Fatalf("SetHeatPump: %v", err)
	}
	if !got || !cache.GetStatus().HeatPump.RelayOn {
		t.Errorf("heat pump on: command=%v cache=%v", got, cache.GetStatus().HeatPump.RelayOn)
	}
}

func TestCommanderSetRuleEnabledComputesMask(t *testing.T) {
	var got []string
	client := &fakeCommandClient{setRules: func(rules []string) error {
		got = append([]string(nil), rules...)
		return nil
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.SetRuleEnabled(context.Background(), "legionella", true); err != nil {
		t.Fatalf("SetRuleEnabled: %v", err)
	}

	want := []string{"MIN_TEMPERATURE", "HEAT_PUMP_CONTROL", "BOILER_CONTROL", "LEGIONELLA"}
	if !sameStringSet(got, want) {
		t.Errorf("rules = %v, want set %v", got, want)
	}
	rule := findRule(cache.GetRules(), 8)
	if rule == nil || !rule.IsEnabled {
		t.Errorf("cached legionella = %+v", rule)
	}
}

func TestCommanderSetRuleRequiresRulesCache(t *testing.T) {
	commander := NewTankCommander(&fakeCommandClient{}, &TankService{})

	if err := commander.SetRuleEnabled(context.Background(), "LEGIONELLA", true); !errors.Is(err, ErrRulesUnavailable) {
		t.Fatalf("error = %v, want ErrRulesUnavailable", err)
	}
}

func TestCommanderWriteConfig(t *testing.T) {
	var gotName string
	var gotValue int32
	client := &fakeCommandClient{writeConfig: func(name string, value int32) error {
		gotName, gotValue = name, value
		return nil
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.WriteConfig(context.Background(), "minTemp", "target", 55); err != nil {
		t.Fatalf("WriteConfig: %v", err)
	}
	if gotName != "minTempTarget" || gotValue != 55 {
		t.Errorf("adapter write = %q %d", gotName, gotValue)
	}
	if target := cache.GetConfig().MinTemp.Target; target != 55 {
		t.Errorf("cached target = %d, want 55", target)
	}
}

func TestCommanderWriteConfigValidation(t *testing.T) {
	commander := NewTankCommander(&fakeCommandClient{}, populatedTank())

	tests := []struct {
		name      string
		group     string
		param     string
		value     int32
		wantField string
	}{
		{name: "unknown group", group: "nope", param: "target", value: 50, wantField: "group"},
		{name: "unknown param", group: "minTemp", param: "nope", value: 50, wantField: "param"},
		{name: "out of range", group: "minTemp", param: "target", value: 91, wantField: "value"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := commander.WriteConfig(context.Background(), test.group, test.param, test.value)
			var validation *ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("error = %v, want ValidationError", err)
			}
			if len(validation.Errors) != 1 || validation.Errors[0].Field != test.wantField {
				t.Errorf("validation = %+v, want field %q", validation.Errors, test.wantField)
			}
		})
	}
}

func TestCommanderResetConfigAndNotifyEnergy(t *testing.T) {
	var mask int32
	var watts int32
	refreshed := make(chan struct{}, 1)
	client := &fakeCommandClient{
		resetConfig: func(value int32) error { mask = value; return nil },
		notify:      func(value int32) error { watts = value; return nil },
		getConfig: func() (*models.WaterTankConfig, error) {
			refreshed <- struct{}{}
			return &models.WaterTankConfig{
				MinTemp: models.MinTempConfig{Trigger: 30, Target: 40},
			}, nil
		},
	}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.ResetConfig(context.Background(), 65535); err != nil {
		t.Fatalf("ResetConfig: %v", err)
	}
	if err := commander.NotifyEnergy(context.Background(), -700); err != nil {
		t.Fatalf("NotifyEnergy: %v", err)
	}
	if mask != 65535 || watts != -700 {
		t.Errorf("mask=%d watts=%d", mask, watts)
	}

	select {
	case <-refreshed:
	case <-time.After(time.Second):
		t.Fatal("config refresh was not triggered")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if target := cache.GetConfig().MinTemp.Target; target == 40 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("config cache was not refreshed: %+v", cache.GetConfig())
}

func TestCommanderClassifiesUpstreamErrors(t *testing.T) {
	client := &fakeCommandClient{setHeatPump: func(bool) error {
		return fmt.Errorf("%w: rejected", grpcclient.ErrWriteRejected)
	}}
	commander := NewTankCommander(client, populatedTank())

	if err := commander.SetHeatPump(context.Background(), true); !errors.Is(err, ErrUpstreamRejected) {
		t.Fatalf("error = %v, want ErrUpstreamRejected", err)
	}
}

func sameStringSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	counts := make(map[string]int, len(got))
	for _, value := range got {
		counts[value]++
	}
	for _, value := range want {
		counts[value]--
	}
	for _, count := range counts {
		if count != 0 {
			return false
		}
	}
	return true
}
