package models

import "strings"

// DebugRuleName is the controller's manual debug override rule (DebugRule, bit 7).
// It is not an automation rule: enabling it alone disables every other rule and
// hands the pot / relay to the debug values. GoWater drives it through the debug
// endpoints, not the rules table.
const DebugRuleName = "DEBUG_OVERRIDE"

// Debug override configuration (holding registers 256/257), applied only while the
// DEBUG_OVERRIDE rule owns the hardware.
const (
	DebugGroup        = "debug"
	DebugPotStepParam = "potStep"
	DebugRelayParam   = "relay"
)

// RuleSpec describes one rule bit exposed by the adapter. ID is the rule bit
// reported by WATER_TANK_RULE_STATE (and used in every rule mask): bit0 MinTemp,
// bit1 HighProd, bit2 HotWaterBoost, bit3 Legionella, bit4 LowTempBoost,
// bit5 HeatPumpControl (heat-pump aggregator), bit6 BoilerControl (boiler
// aggregator). The controller owns the layout - never renumber these locally.
type RuleSpec struct {
	ID      int
	Name    string
	OneShot bool
}

var ruleSpecs = []RuleSpec{
	{ID: 1, Name: "MIN_TEMPERATURE"},
	{ID: 2, Name: "HIGH_PRODUCTION_YIELD"},
	{ID: 4, Name: "HOT_WATER_BOOST", OneShot: true},
	{ID: 8, Name: "LEGIONELLA", OneShot: true},
	{ID: 16, Name: "LOW_TEMPERATURE_BOOST"},
	{ID: 32, Name: "HEAT_PUMP_CONTROL"},
	{ID: 64, Name: "BOILER_CONTROL"},
}

// LookupRule resolves a rule name case-insensitively and returns the canonical
// adapter name.
func LookupRule(name string) (RuleSpec, bool) {
	name = strings.ToUpper(strings.TrimSpace(name))
	for _, rule := range ruleSpecs {
		if rule.Name == name {
			return rule, true
		}
	}
	return RuleSpec{}, false
}

// RuleCount returns the number of rules known to GoWater.
func RuleCount() int {
	return len(ruleSpecs)
}

// IsOneShotRule reports whether a rule is a one-shot action that self-disables
// after reaching its target.
func IsOneShotRule(name string) bool {
	spec, ok := LookupRule(name)
	return ok && spec.OneShot
}

// ConfigParamSpec is the single source of truth for writable water tank
// configuration parameters: API group/param, adapter name and domain range.
type ConfigParamSpec struct {
	Group       string
	Param       string
	AdapterName string
	Min         int32
	Max         int32
}

var configParamSpecs = []ConfigParamSpec{
	{Group: "minTemp", Param: "trigger", AdapterName: "minTempTrigger", Min: 0, Max: 90},
	{Group: "minTemp", Param: "target", AdapterName: "minTempTarget", Min: 0, Max: 90},

	{Group: "highProd", Param: "maxTankTemp", AdapterName: "highProdMaxTank", Min: 0, Max: 90},
	{Group: "highProd", Param: "minRunTime", AdapterName: "highProdMinRunTime", Min: 0, Max: 255},
	{Group: "highProd", Param: "confirmationTime", AdapterName: "highProdConfirmationTime", Min: 0, Max: 255},
	{Group: "highProd", Param: "watchdogTimeout", AdapterName: "highProdWatchdogTimeout", Min: 0, Max: 255},
	{Group: "highProd", Param: "pvThreshold", AdapterName: "highProdPvThreshold", Min: -32768, Max: 32767},
	{Group: "highProd", Param: "importLimit", AdapterName: "highProdImportLimit", Min: 0, Max: 65535},

	{Group: "hotWaterBoost", Param: "target", AdapterName: "hotWaterBoostTarget", Min: 0, Max: 90},

	{Group: "lowTempBoost", Param: "trigger", AdapterName: "lowTempBoostTrigger", Min: 0, Max: 90},
	{Group: "lowTempBoost", Param: "target", AdapterName: "lowTempBoostTarget", Min: 0, Max: 90},

	{Group: "display", Param: "topColdMedium", AdapterName: "displayTopColdMedium", Min: 0, Max: 90},
	{Group: "display", Param: "topMediumHigh", AdapterName: "displayTopMediumHigh", Min: 0, Max: 90},
	{Group: "display", Param: "bottomColdMedium", AdapterName: "displayBottomColdMedium", Min: 0, Max: 90},
	{Group: "display", Param: "bottomMediumHigh", AdapterName: "displayBottomMediumHigh", Min: 0, Max: 90},

	{Group: "boiler", Param: "sensorTimeoutMin", AdapterName: "boilerSensorTimeout", Min: 0, Max: 255},
	{Group: "boiler", Param: "efficiencyTimeoutMin", AdapterName: "boilerEfficiencyTimeout", Min: 0, Max: 255},

	{Group: "system", Param: "topSensorOffset", AdapterName: "systemTopSensorOffset", Min: -32768, Max: 32767},
	{Group: "system", Param: "bottomSensorOffset", AdapterName: "systemBottomSensorOffset", Min: -32768, Max: 32767},
	{Group: "system", Param: "logLevel", AdapterName: "systemLogLevel", Min: 0, Max: 6},

	{Group: DebugGroup, Param: DebugPotStepParam, AdapterName: "debugPotStep", Min: 0, Max: 255},
	{Group: DebugGroup, Param: DebugRelayParam, AdapterName: "debugRelayState", Min: 0, Max: 1},
}

// IsConfigGroup reports whether the group is known.
func IsConfigGroup(group string) bool {
	group = strings.TrimSpace(group)
	for _, spec := range configParamSpecs {
		if strings.EqualFold(spec.Group, group) {
			return true
		}
	}
	return false
}

// LookupConfigParam resolves group/param case-insensitively.
func LookupConfigParam(group, param string) (ConfigParamSpec, bool) {
	group = strings.TrimSpace(group)
	param = strings.TrimSpace(param)
	for _, spec := range configParamSpecs {
		if strings.EqualFold(spec.Group, group) && strings.EqualFold(spec.Param, param) {
			return spec, true
		}
	}
	return ConfigParamSpec{}, false
}

// Apply updates the cached configuration with the new value.
func (s ConfigParamSpec) Apply(config *WaterTankConfig, value int32) {
	switch s.AdapterName {
	case "minTempTrigger":
		config.MinTemp.Trigger = value
	case "minTempTarget":
		config.MinTemp.Target = value
	case "highProdMaxTank":
		config.HighProd.MaxTankTemp = value
	case "highProdMinRunTime":
		config.HighProd.MinRunTime = value
	case "highProdConfirmationTime":
		config.HighProd.ConfirmationTime = value
	case "highProdWatchdogTimeout":
		config.HighProd.WatchdogTimeout = value
	case "highProdPvThreshold":
		config.HighProd.PvThreshold = value
	case "highProdImportLimit":
		config.HighProd.ImportLimit = value
	case "lowTempBoostTrigger":
		config.LowTempBoost.Trigger = value
	case "lowTempBoostTarget":
		config.LowTempBoost.Target = value
	case "displayTopColdMedium":
		config.Display.Top.ColdMedium = value
	case "displayTopMediumHigh":
		config.Display.Top.MediumHigh = value
	case "displayBottomColdMedium":
		config.Display.Bottom.ColdMedium = value
	case "displayBottomMediumHigh":
		config.Display.Bottom.MediumHigh = value
	case "boilerSensorTimeout":
		config.Boiler.SensorTimeoutMin = value
	case "boilerEfficiencyTimeout":
		config.Boiler.EfficiencyTimeoutMin = value
	case "hotWaterBoostTarget":
		config.HotWaterBoost.Target = value
	case "systemTopSensorOffset":
		config.System.TopSensorOffset = value
	case "systemBottomSensorOffset":
		config.System.BottomSensorOffset = value
	case "systemLogLevel":
		config.System.LogLevel = value
	case "debugPotStep":
		config.Debug.PotStep = value
	case "debugRelayState":
		config.Debug.Relay = value
	}
}
