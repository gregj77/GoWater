package models

// WaterTankStatus is the WATER_TANK_STATUS response model (input registers 0..5).
type WaterTankStatus struct {
	Top             SensorStatus   `json:"top"`
	Bottom          SensorStatus   `json:"bottom"`
	HeatPump        HeatPumpStatus `json:"heatPump"`
	Boiler          BoilerStatus   `json:"boiler"`
	HeatingProgress int            `json:"heatingProgress"`
}

type SensorStatus struct {
	Temperature float64 `json:"temperature"`
	Status      string  `json:"status"`
}

// HeatPumpStatus is the heat pump relay state (input register 2) plus the
// number of rules that currently request the pump (input register 5).
type HeatPumpStatus struct {
	RelayOn      bool `json:"relayOn"`
	RequestCount int  `json:"requestCount"`
}

// BoilerStatus is the gas boiler state decoded from input register 3. Setpoint is
// the aggregated request - the hottest of all active boiler requests, where 90
// means "no request". GivenToBoiler is the temperature the emulated NTC sensor
// currently feeds to the boiler (90 = idle/off).
type BoilerStatus struct {
	Setpoint      int `json:"setpoint"`
	GivenToBoiler int `json:"givenToBoiler"`
}

// RuleStateValue is the per-rule lifecycle state reported by
// WATER_TANK_RULE_STATE (one input register per rule). It answers "why" a rule
// is not running: DISABLED (excluded from the policy), IDLE (enabled but idle),
// RUNNING, COMPLETED (one-shot finished) or TRIPPED (safety stop).
type RuleStateValue string

const (
	RuleStateDisabled  RuleStateValue = "DISABLED"
	RuleStateIdle      RuleStateValue = "IDLE"
	RuleStateRunning   RuleStateValue = "RUNNING"
	RuleStateCompleted RuleStateValue = "COMPLETED"
	RuleStateTripped   RuleStateValue = "TRIPPED"
	RuleStateUnknown   RuleStateValue = "UNKNOWN"
)

// RuleStatus is one entry exposed by GoWater's /watertank/rules endpoint. It is
// derived from a single WATER_TANK_RULE_STATE read (input registers 6..23): the
// two aggregate masks give IsActive (running mask) and IsEnabled (enabled mask),
// while State carries the lifecycle. ID is the rule bit (see RuleSpec).
type RuleStatus struct {
	ID        int            `json:"id"`
	Name      string         `json:"name"`
	IsActive  bool           `json:"isActive"`
	IsEnabled bool           `json:"isEnabled"`
	State     RuleStateValue `json:"state"`
}

// RuleStateResponse is the raw WATER_TANK_RULE_STATE payload: the running and
// enabled policy masks plus the per-rule lifecycle state.
type RuleStateResponse struct {
	RunningRulesMask int            `json:"runningRulesMask"`
	EnabledRulesMask int            `json:"enabledRulesMask"`
	RuleStates       []RawRuleState `json:"ruleStates"`
}

// RawRuleState is a single ruleStates[] entry - only id/name/state; the masks
// live once at the top level.
type RawRuleState struct {
	ID    int            `json:"id"`
	Name  string         `json:"name"`
	State RuleStateValue `json:"state"`
}

// Rules flattens the raw response into one RuleStatus per rule, deriving
// isActive/isEnabled from the aggregate masks (ID is the rule bit).
func (r RuleStateResponse) Rules() []RuleStatus {
	rules := make([]RuleStatus, 0, len(r.RuleStates))
	for _, state := range r.RuleStates {
		rules = append(rules, RuleStatus{
			ID:        state.ID,
			Name:      state.Name,
			IsActive:  r.RunningRulesMask&state.ID != 0,
			IsEnabled: r.EnabledRulesMask&state.ID != 0,
			State:     state.State,
		})
	}
	return rules
}

// WaterTankConfig jest zagregowanym modelem konfiguracji z 7 grup odczytu.
// Klucze JSON odpowiadają realnym odpowiedziom adaptera.
type WaterTankConfig struct {
	MinTemp       MinTempConfig       `json:"minTemp"`
	HighProd      HighProdConfig      `json:"highProd"`
	HotWaterBoost HotWaterBoostConfig `json:"hotWaterBoost"`
	LowTempBoost  LowTempBoostConfig  `json:"lowTempBoost"`
	Display       DisplayConfig       `json:"display"`
	Boiler        BoilerConfig        `json:"boiler"`
	System        SystemConfig        `json:"system"`
	// Debug is the manual debug override (registers 256/257). It is not read
	// back from the controller (the holding block is sparse and the debug group
	// has no read function), so it only reflects the last value GoWater wrote.
	Debug DebugConfig `json:"debug"`
}

type MinTempConfig struct {
	Trigger int32 `json:"trigger"`
	Target  int32 `json:"target"`
}

type HighProdConfig struct {
	MaxTankTemp      int32 `json:"maxTankTemp"`
	MinRunTime       int32 `json:"minRunTime"`
	ConfirmationTime int32 `json:"confirmationTime"`
	WatchdogTimeout  int32 `json:"watchdogTimeout"`
	PvThreshold      int32 `json:"pvThreshold"`
	ImportLimit      int32 `json:"importLimit"`
}

type LowTempBoostConfig struct {
	Trigger int32 `json:"trigger"`
	Target  int32 `json:"target"`
}

// HotWaterBoostConfig is the fixed-target hot water boost setpoint
// (holding register 216).
type HotWaterBoostConfig struct {
	Target int32 `json:"target"`
}

type DisplayConfig struct {
	Top    DisplayZoneConfig `json:"top"`
	Bottom DisplayZoneConfig `json:"bottom"`
}

type DisplayZoneConfig struct {
	ColdMedium int32 `json:"coldMedium"`
	MediumHigh int32 `json:"mediumHigh"`
}

type BoilerConfig struct {
	SensorTimeoutMin     int32 `json:"sensorTimeoutMin"`
	EfficiencyTimeoutMin int32 `json:"efficiencyTimeoutMin"`
}

// DebugConfig is the manual debug override state (holding registers 256/257):
// the raw MCP41010 pot step (0..255) and the heat-pump relay (0/1). Only applied
// while the DEBUG_OVERRIDE rule owns the hardware.
type DebugConfig struct {
	PotStep int32 `json:"potStep"`
	Relay   int32 `json:"relay"`
}

// SystemConfig is the controller system/calibration group (holding registers
// 332..334): sensor calibration offsets in 0.1 C (signed) and the ArduinoLog
// verbosity of the debug console (0..6).
type SystemConfig struct {
	TopSensorOffset    int32 `json:"topSensorOffset"`
	BottomSensorOffset int32 `json:"bottomSensorOffset"`
	LogLevel           int32 `json:"logLevel"`
}
