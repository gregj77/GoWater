// Package metrics defines and updates the Prometheus metrics exposed by
// GoWater. Register must be called once before serving /metrics.
package metrics

import (
	"strconv"
	"sync"

	"github.com/gregj77/GoWater/internal/models"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	registerOnce sync.Once

	topTemperature = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_top_temperature_celsius",
		Help: "Water tank top sensor temperature in Celsius.",
	})
	bottomTemperature = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_bottom_temperature_celsius",
		Help: "Water tank bottom sensor temperature in Celsius.",
	})
	heatPumpRelayOn = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_heat_pump_relay_on",
		Help: "Heat pump relay state (1 = on, 0 = off).",
	})
	heatPumpRequestCount = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_heat_pump_request_count",
		Help: "Number of rules currently requesting the heat pump.",
	})
	boilerSetpoint = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_boiler_setpoint_celsius",
		Help: "Aggregated gas boiler setpoint in Celsius (90 = no request).",
	})
	boilerGivenTemperature = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_boiler_given_temperature_celsius",
		Help: "Temperature the emulated NTC sensor feeds to the gas boiler in Celsius (90 = idle/off).",
	})
	heatingProgress = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_heating_progress_percent",
		Help: "Boiler heating progress in percent (-1 = last cycle ended in a safety stop).",
	})
	currentPower = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "watertank_current_power_watts",
		Help: "Current energy balance in watts (negative = export).",
	})
	ruleActive = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "watertank_rule_active",
		Help: "Whether a water tank rule is active (1 = active, 0 = inactive).",
	}, []string{"rule_id", "rule_name"})
	ruleEnabled = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "watertank_rule_enabled",
		Help: "Whether a water tank rule is enabled (1 = enabled, 0 = disabled).",
	}, []string{"rule_id", "rule_name"})
	httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "watertank_http_requests_total",
		Help: "Total number of HTTP requests handled by the API.",
	}, []string{"method", "route", "status"})
	httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "watertank_http_request_duration_seconds",
		Help:    "HTTP request duration in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "route"})
	commandTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "watertank_command_total",
		Help: "Total number of adapter write commands.",
	}, []string{"command", "result"})
	commandDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "watertank_command_duration_seconds",
		Help:    "Adapter write command duration in seconds.",
		Buckets: prometheus.DefBuckets,
	}, []string{"command"})
	schedulerExecuted = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "watertank_scheduler_executed_total",
		Help: "Total number of executed scheduler actions.",
	}, []string{"action"})
	schedulerErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "watertank_scheduler_errors_total",
		Help: "Total number of failed scheduler actions.",
	}, []string{"action"})
)

// Register registers the domain metrics exactly once. Go/process collectors
// are already part of the default Prometheus registry.
func Register() {
	registerOnce.Do(func() {
		prometheus.MustRegister(
			topTemperature,
			bottomTemperature,
			heatPumpRelayOn,
			heatPumpRequestCount,
			boilerSetpoint,
			boilerGivenTemperature,
			heatingProgress,
			currentPower,
			ruleActive,
			ruleEnabled,
			httpRequests,
			httpDuration,
			commandTotal,
			commandDuration,
			schedulerExecuted,
			schedulerErrors,
		)
	})
}

func ObserveStatus(status models.WaterTankStatus) {
	topTemperature.Set(status.Top.Temperature)
	bottomTemperature.Set(status.Bottom.Temperature)
	heatPumpRelayOn.Set(boolValue(status.HeatPump.RelayOn))
	heatPumpRequestCount.Set(float64(status.HeatPump.RequestCount))
	boilerSetpoint.Set(float64(status.Boiler.Setpoint))
	boilerGivenTemperature.Set(float64(status.Boiler.GivenToBoiler))
	heatingProgress.Set(float64(status.HeatingProgress))
}

func ObserveEnergy(watts int32) {
	currentPower.Set(float64(watts))
}

func ObserveRules(rules []models.RuleStatus) {
	ruleActive.Reset()
	ruleEnabled.Reset()
	for _, rule := range rules {
		id := strconv.Itoa(rule.ID)
		ruleActive.WithLabelValues(id, rule.Name).Set(boolValue(rule.IsActive))
		ruleEnabled.WithLabelValues(id, rule.Name).Set(boolValue(rule.IsEnabled))
	}
}

func ObserveHTTPRequest(method, route string, status int, seconds float64) {
	httpRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	httpDuration.WithLabelValues(method, route).Observe(seconds)
}

func ObserveCommand(command string, err error, seconds float64) {
	result := "success"
	if err != nil {
		result = "error"
	}
	commandTotal.WithLabelValues(command, result).Inc()
	commandDuration.WithLabelValues(command).Observe(seconds)
}

func ObserveSchedulerResult(action string, err error) {
	if err != nil {
		schedulerErrors.WithLabelValues(action).Inc()
		return
	}
	schedulerExecuted.WithLabelValues(action).Inc()
}

func boolValue(value bool) float64 {
	if value {
		return 1
	}
	return 0
}
