package models

import "strings"

// BoilerSetpoint is one of the boiler output temperatures accepted by the
// adapter. SWITCH_OFF is represented by the 90 C sentinel.
type BoilerSetpoint struct {
	Name              string
	OutputTemperature float64
}

var boilerSetpoints = []BoilerSetpoint{
	{Name: "REQUEST_25_CELSIUS", OutputTemperature: 25},
	{Name: "REQUEST_35_CELSIUS", OutputTemperature: 35},
	{Name: "REQUEST_45_CELSIUS", OutputTemperature: 45},
	{Name: "REQUEST_55_CELSIUS", OutputTemperature: 55},
	{Name: "REQUEST_65_CELSIUS", OutputTemperature: 65},
	{Name: "REQUEST_75_CELSIUS", OutputTemperature: 75},
	{Name: "SWITCH_OFF", OutputTemperature: 90},
}

// LookupBoilerSetpoint resolves a setpoint name case-insensitively and returns
// the canonical adapter name.
func LookupBoilerSetpoint(name string) (BoilerSetpoint, bool) {
	name = strings.ToUpper(strings.TrimSpace(name))
	for _, setpoint := range boilerSetpoints {
		if setpoint.Name == name {
			return setpoint, true
		}
	}
	return BoilerSetpoint{}, false
}

// BoilerSetpointNames returns canonical setpoint names in a stable order.
func BoilerSetpointNames() []string {
	names := make([]string, 0, len(boilerSetpoints))
	for _, setpoint := range boilerSetpoints {
		names = append(names, setpoint.Name)
	}
	return names
}

// RuleSpec describes one rule bit exposed by the adapter.
type RuleSpec struct {
	ID   int
	Name string
}

var ruleSpecs = []RuleSpec{
	{ID: 1, Name: "MIN_TEMPERATURE"},
	{ID: 2, Name: "HIGH_PRODUCTION_YIELD"},
	{ID: 4, Name: "HOT_WATER_BOOST"},
	{ID: 8, Name: "LEGIONELLA"},
	{ID: 16, Name: "LOW_TEMPERATURE_BOOST"},
	{ID: 16384, Name: "HEAT_PUMP_CONTROL"},
	{ID: 32768, Name: "BOILER_CONTROL"},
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

	{Group: "lowTempBoost", Param: "trigger", AdapterName: "lowTempBoostTrigger", Min: 0, Max: 90},
	{Group: "lowTempBoost", Param: "target", AdapterName: "lowTempBoostTarget", Min: 0, Max: 90},

	{Group: "display", Param: "topColdMedium", AdapterName: "displayTopColdMedium", Min: 0, Max: 90},
	{Group: "display", Param: "topMediumHigh", AdapterName: "displayTopMediumHigh", Min: 0, Max: 90},
	{Group: "display", Param: "bottomColdMedium", AdapterName: "displayBottomColdMedium", Min: 0, Max: 90},
	{Group: "display", Param: "bottomMediumHigh", AdapterName: "displayBottomMediumHigh", Min: 0, Max: 90},

	{Group: "boiler", Param: "sensorTimeoutMin", AdapterName: "boilerSensorTimeout", Min: 0, Max: 255},
	{Group: "boiler", Param: "efficiencyTimeoutMin", AdapterName: "boilerEfficiencyTimeout", Min: 0, Max: 255},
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
	}
}
