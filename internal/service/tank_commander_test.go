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

	setRules     func([]string) error
	triggerRules func([]string) error
	cancelRules  func([]string) error
	writeConfig  func(string, int32) error
	resetConfig  func(int32) error
	notify       func(int32) error
	getConfig    func() (*models.WaterTankConfig, error)
	getRules     func() ([]models.RuleStatus, error)
}

func (f *fakeCommandClient) SetRules(_ context.Context, rules []string) error {
	if f.setRules != nil {
		return f.setRules(rules)
	}
	return nil
}

func (f *fakeCommandClient) TriggerRules(_ context.Context, rules []string) error {
	if f.triggerRules != nil {
		return f.triggerRules(rules)
	}
	return nil
}

func (f *fakeCommandClient) CancelRules(_ context.Context, rules []string) error {
	if f.cancelRules != nil {
		return f.cancelRules(rules)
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

func (f *fakeCommandClient) GetRules(_ context.Context) ([]models.RuleStatus, error) {
	if f.getRules != nil {
		return f.getRules()
	}
	return nil, errors.New("fake rules not available")
}

func populatedTank() *TankService {
	now := time.Now()
	return &TankService{
		status: models.WaterTankStatus{
			Boiler:   models.BoilerStatus{Setpoint: 90, GivenToBoiler: 90},
			HeatPump: models.HeatPumpStatus{RelayOn: false},
		},
		statusUpdatedAt: now,
		rules: []models.RuleStatus{
			{ID: 1, Name: "MIN_TEMPERATURE", IsEnabled: true},
			{ID: 2, Name: "HIGH_PRODUCTION_YIELD", IsEnabled: false},
			{ID: 4, Name: "HOT_WATER_BOOST", IsEnabled: false},
			{ID: 8, Name: "LEGIONELLA", IsEnabled: false},
			{ID: 16, Name: "LOW_TEMPERATURE_BOOST", IsEnabled: false},
			{ID: 32, Name: "HEAT_PUMP_CONTROL", IsEnabled: true},
			{ID: 64, Name: "BOILER_CONTROL", IsEnabled: true},
		},
		rulesUpdatedAt: now,
		config: models.WaterTankConfig{
			MinTemp:       models.MinTempConfig{Trigger: 35, Target: 45},
			HotWaterBoost: models.HotWaterBoostConfig{Target: 60},
			System:        models.SystemConfig{TopSensorOffset: 0, BottomSensorOffset: 0, LogLevel: 3},
		},
		configUpdatedAt: now,
	}
}

func TestCommanderOneShotRuleRunAndStop(t *testing.T) {
	var triggered [][]string
	client := &fakeCommandClient{triggerRules: func(rules []string) error {
		triggered = append(triggered, append([]string(nil), rules...))
		return nil
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.SetRuleEnabled(context.Background(), "HOT_WATER_BOOST", true); err != nil {
		t.Fatalf("run one-shot: %v", err)
	}
	rule := findRule(cache.GetRules(), 4)
	if rule == nil || !rule.IsEnabled || !rule.IsActive {
		t.Fatalf("running hot water boost = %+v", rule)
	}
	// Re-sending the enabled mask leaves an already-enabled rule untouched, so
	// the run itself has to go out as CMD_TRIGGER_RULE holding just this rule.
	if len(triggered) != 1 || len(triggered[0]) != 1 || triggered[0][0] != "HOT_WATER_BOOST" {
		t.Fatalf("triggered = %v, want [[HOT_WATER_BOOST]]", triggered)
	}

	if err := commander.SetRuleEnabled(context.Background(), "HOT_WATER_BOOST", false); err != nil {
		t.Fatalf("stop one-shot: %v", err)
	}
	rule = findRule(cache.GetRules(), 4)
	if rule == nil || rule.IsEnabled || rule.IsActive {
		t.Fatalf("stopped hot water boost = %+v", rule)
	}
	if len(triggered) != 1 {
		t.Fatalf("disabling must not trigger: %v", triggered)
	}
}

func TestCommanderContinuousRuleIsNotTriggered(t *testing.T) {
	var triggered int
	client := &fakeCommandClient{triggerRules: func([]string) error {
		triggered++
		return nil
	}}
	commander := NewTankCommander(client, populatedTank())

	if err := commander.SetRuleEnabled(context.Background(), "MIN_TEMPERATURE", true); err != nil {
		t.Fatalf("SetRuleEnabled: %v", err)
	}
	if triggered != 0 {
		t.Fatalf("continuous rules must not be triggered, got %d calls", triggered)
	}
}

func TestCommanderTriggerFailureIsReported(t *testing.T) {
	client := &fakeCommandClient{triggerRules: func([]string) error {
		return fmt.Errorf("%w: rejected", grpcclient.ErrWriteRejected)
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	err := commander.SetRuleEnabled(context.Background(), "HOT_WATER_BOOST", true)
	if !errors.Is(err, ErrUpstreamRejected) {
		t.Fatalf("error = %v, want ErrUpstreamRejected", err)
	}
	rule := findRule(cache.GetRules(), 4)
	if rule == nil || !rule.IsEnabled || rule.IsActive {
		t.Fatalf("rule after failed trigger = %+v", rule)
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

func TestCommanderReadsRulesOnColdCache(t *testing.T) {
	var got []string
	client := &fakeCommandClient{
		getRules: func() ([]models.RuleStatus, error) {
			var rules []models.RuleStatus
			for _, spec := range []struct {
				id   int
				name string
			}{
				{1, "MIN_TEMPERATURE"},
				{2, "HIGH_PRODUCTION_YIELD"},
				{4, "HOT_WATER_BOOST"},
				{8, "LEGIONELLA"},
				{16, "LOW_TEMPERATURE_BOOST"},
				{32, "HEAT_PUMP_CONTROL"},
				{64, "BOILER_CONTROL"},
			} {
				rules = append(rules, models.RuleStatus{ID: spec.id, Name: spec.name, IsEnabled: true})
			}
			return rules, nil
		},
		setRules: func(rules []string) error {
			got = append([]string(nil), rules...)
			return nil
		},
	}
	cache := &TankService{}
	commander := NewTankCommander(client, cache)

	if err := commander.SetRuleEnabled(context.Background(), "LEGIONELLA", false); err != nil {
		t.Fatalf("SetRuleEnabled: %v", err)
	}
	// With a cold cache the commander reads the snapshot on demand, so it can
	// still compute the full policy mask and drop the disabled rule.
	if len(got) != 6 {
		t.Errorf("mask size = %d, want 6", len(got))
	}
	for _, name := range got {
		if name == "LEGIONELLA" {
			t.Errorf("disabled rule leaked into mask: %v", got)
		}
	}
	if rule := findRule(cache.GetRules(), 8); rule == nil || rule.IsEnabled {
		t.Fatalf("legionella after disable = %+v", rule)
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

func TestCommanderWriteConfigNewGroups(t *testing.T) {
	var gotName string
	var gotValue int32
	client := &fakeCommandClient{writeConfig: func(name string, value int32) error {
		gotName, gotValue = name, value
		return nil
	}}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.WriteConfig(context.Background(), "hotWaterBoost", "target", 70); err != nil {
		t.Fatalf("WriteConfig hotWaterBoost: %v", err)
	}
	if gotName != "hotWaterBoostTarget" || gotValue != 70 {
		t.Errorf("adapter write = %q %d, want hotWaterBoostTarget 70", gotName, gotValue)
	}
	if target := cache.GetConfig().HotWaterBoost.Target; target != 70 {
		t.Errorf("cached hot water boost = %d, want 70", target)
	}

	if err := commander.WriteConfig(context.Background(), "system", "logLevel", 5); err != nil {
		t.Fatalf("WriteConfig system: %v", err)
	}
	if gotName != "systemLogLevel" || gotValue != 5 {
		t.Errorf("adapter write = %q %d, want systemLogLevel 5", gotName, gotValue)
	}
	if level := cache.GetConfig().System.LogLevel; level != 5 {
		t.Errorf("cached log level = %d, want 5", level)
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
	client := &fakeCommandClient{notify: func(int32) error {
		return fmt.Errorf("%w: rejected", grpcclient.ErrWriteRejected)
	}}
	commander := NewTankCommander(client, populatedTank())

	if err := commander.NotifyEnergy(context.Background(), -700); !errors.Is(err, ErrUpstreamRejected) {
		t.Fatalf("error = %v, want ErrUpstreamRejected", err)
	}
}

func TestCommanderDebugOverrideTakesExclusiveControl(t *testing.T) {
	var setRules []string
	client := &fakeCommandClient{
		setRules:    func(rules []string) error { setRules = append([]string(nil), rules...); return nil },
		writeConfig: func(string, int32) error { return nil },
	}
	cache := populatedTank()
	commander := NewTankCommander(client, cache)

	if err := commander.ApplyDebugOverride(context.Background(), 100, true); err != nil {
		t.Fatalf("ApplyDebugOverride: %v", err)
	}
	// The takeover must be the exclusive DEBUG_OVERRIDE mask, not the previous set.
	if len(setRules) != 1 || setRules[0] != models.DebugRuleName {
		t.Fatalf("setRules = %v, want [%s]", setRules, models.DebugRuleName)
	}
	if got := cache.GetConfig().Debug; got.PotStep != 100 || got.Relay != 1 {
		t.Errorf("cached debug = %+v, want potStep 100 relay 1", got)
	}

	// Release restores the policy captured before the takeover.
	setRules = nil
	if err := commander.ReleaseDebugOverride(context.Background()); err != nil {
		t.Fatalf("ReleaseDebugOverride: %v", err)
	}
	want := []string{"MIN_TEMPERATURE", "HEAT_PUMP_CONTROL", "BOILER_CONTROL"}
	if !sameStringSet(setRules, want) {
		t.Errorf("restored rules = %v, want set %v", setRules, want)
	}
}

func TestCommanderReleaseWithoutTakeoverUsesDefaultPolicy(t *testing.T) {
	var got []string
	client := &fakeCommandClient{setRules: func(rules []string) error {
		got = append([]string(nil), rules...)
		return nil
	}}
	commander := NewTankCommander(client, populatedTank())

	if err := commander.ReleaseDebugOverride(context.Background()); err != nil {
		t.Fatalf("ReleaseDebugOverride: %v", err)
	}
	if !sameStringSet(got, defaultRulePolicy) {
		t.Errorf("rules = %v, want the default policy %v", got, defaultRulePolicy)
	}
}

func TestCommanderDebugOverrideValidatesPotStep(t *testing.T) {
	commander := NewTankCommander(&fakeCommandClient{}, populatedTank())

	err := commander.ApplyDebugOverride(context.Background(), 300, false)
	var validation *ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
	if len(validation.Errors) != 1 || validation.Errors[0].Field != "potStep" {
		t.Errorf("validation = %+v, want field potStep", validation.Errors)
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

func findRule(rules []models.RuleStatus, id int) *models.RuleStatus {
	for i := range rules {
		if rules[i].ID == id {
			return &rules[i]
		}
	}
	return nil
}
