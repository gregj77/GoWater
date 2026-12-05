package models

// WaterTankStatus is the WATER_TANK_COMBINED_STATUS response model.
type WaterTankStatus struct {
	Top      SensorStatus   `json:"top"`
	Bottom   SensorStatus   `json:"bottom"`
	Boiler   BoilerOutput   `json:"boiler"`
	HeatPump HeatPumpStatus `json:"heatPump"`
}

type SensorStatus struct {
	Temperature float64 `json:"temperature"`
	Status      string  `json:"status"`
}

// BoilerOutput is the analog gas boiler temperature (90 = OFF).
type BoilerOutput struct {
	OutputTemperature float64 `json:"outputTemperature"`
}

// HeatPumpStatus is the heat pump relay state.
type HeatPumpStatus struct {
	RelayOn bool `json:"relayOn"`
}

// RuleStatus jest pojedynczą regułą zwróconą przez WATER_TANK_ACTIVE_RULES
// (isActive) lub WATER_TANK_ENABLED_RULES (isEnabled).
//
// Pola nieobecne w danej odpowiedzi trafiają jako zero-value; scalanie obu
// źródeł robi OR, dlatego null z adaptera jest bezpieczne.
type RuleStatus struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	IsActive  bool   `json:"isActive"`
	IsEnabled bool   `json:"isEnabled"`
}

// MergeRules scala ACTIVE_RULES i ENABLED_RULES po id (kolejność: aktywne,
// potem reguły występujące tylko w ENABLED_RULES).
func MergeRules(active, enabled []RuleStatus) []RuleStatus {
	merged := make([]RuleStatus, 0, len(active)+len(enabled))
	index := make(map[int]int, len(active))

	for _, rule := range active {
		if _, ok := index[rule.ID]; ok {
			continue
		}
		index[rule.ID] = len(merged)
		merged = append(merged, rule)
	}

	for _, rule := range enabled {
		if i, ok := index[rule.ID]; ok {
			merged[i].IsEnabled = merged[i].IsEnabled || rule.IsEnabled
			if merged[i].Name == "" {
				merged[i].Name = rule.Name
			}
			continue
		}
		index[rule.ID] = len(merged)
		merged = append(merged, rule)
	}

	return merged
}

// WaterTankConfig jest zagregowanym modelem konfiguracji z 5 grup odczytu.
// Klucze JSON odpowiadają realnym odpowiedziom adaptera (Faza R).
type WaterTankConfig struct {
	MinTemp      MinTempConfig      `json:"minTemp"`
	HighProd     HighProdConfig     `json:"highProd"`
	LowTempBoost LowTempBoostConfig `json:"lowTempBoost"`
	Display      DisplayConfig      `json:"display"`
	Boiler       BoilerConfig       `json:"boiler"`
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
