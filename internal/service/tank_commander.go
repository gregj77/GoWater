package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	grpcclient "github.com/gregj77/GoWater/internal/grpc"
	"github.com/gregj77/GoWater/internal/metrics"
	"github.com/gregj77/GoWater/internal/models"
)

// TankCommander executes write commands against the adapter and keeps the
// read cache coherent after successful writes. Validation lives here, so REST,
// scheduler and future clients share one source of truth.
type TankCommander struct {
	client grpcclient.Client
	cache  *TankService
}

func NewTankCommander(client grpcclient.Client, cache *TankService) *TankCommander {
	return &TankCommander{client: client, cache: cache}
}

func (c *TankCommander) SetBoiler(ctx context.Context, setpoint string) error {
	spec, ok := models.LookupBoilerSetpoint(setpoint)
	if !ok {
		return validationError("setpoint", "must be one of "+strings.Join(models.BoilerSetpointNames(), ", "))
	}

	start := time.Now()
	statusUpdatedAt := c.cache.StatusUpdatedAt()
	err := c.client.SetBoiler(ctx, spec.Name)
	metrics.ObserveCommand("set_boiler", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	c.cache.applyBoilerOutput(statusUpdatedAt, spec.OutputTemperature)
	return nil
}

func (c *TankCommander) SetHeatPump(ctx context.Context, on bool) error {
	start := time.Now()
	statusUpdatedAt := c.cache.StatusUpdatedAt()
	err := c.client.SetHeatPump(ctx, on)
	metrics.ObserveCommand("set_heat_pump", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	c.cache.applyHeatPumpRelay(statusUpdatedAt, on)
	return nil
}

func (c *TankCommander) SetRuleEnabled(ctx context.Context, name string, enabled bool) error {
	spec, ok := models.LookupRule(name)
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownRule, strings.TrimSpace(name))
	}

	rules, rulesUpdatedAt := c.cache.RulesSnapshot()
	if len(rules) < models.RuleCount() {
		return ErrRulesUnavailable
	}

	enabledSet := make(map[string]bool, len(rules))
	targetPresent := false
	for _, rule := range rules {
		canonical := rule.Name
		if ruleSpec, ok := models.LookupRule(rule.Name); ok {
			canonical = ruleSpec.Name
		}
		if canonical == spec.Name {
			targetPresent = true
		}
		if rule.IsEnabled {
			enabledSet[canonical] = true
		}
	}
	if !targetPresent {
		return ErrRulesUnavailable
	}

	if enabled {
		enabledSet[spec.Name] = true
	} else {
		delete(enabledSet, spec.Name)
	}

	names := make([]string, 0, len(enabledSet))
	for _, rule := range rules {
		canonical := rule.Name
		if ruleSpec, ok := models.LookupRule(rule.Name); ok {
			canonical = ruleSpec.Name
		}
		if enabledSet[canonical] {
			names = append(names, canonical)
			delete(enabledSet, canonical)
		}
	}
	// Preserve any enabled rule that was not present in the cache order.
	for name := range enabledSet {
		names = append(names, name)
	}

	start := time.Now()
	err := c.client.SetRules(ctx, names)
	metrics.ObserveCommand("set_rule", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	c.cache.applyRuleEnabled(rulesUpdatedAt, spec.Name, enabled)
	return nil
}

func (c *TankCommander) WriteConfig(ctx context.Context, group, param string, value int32) error {
	spec, ok := models.LookupConfigParam(group, param)
	if !ok {
		if !models.IsConfigGroup(group) {
			return validationError("group", "must be a known configuration group")
		}
		return validationError("param", "must be a known parameter for group "+strings.TrimSpace(group))
	}
	if value < spec.Min || value > spec.Max {
		return validationError("value", fmt.Sprintf("must be between %d and %d", spec.Min, spec.Max))
	}

	start := time.Now()
	configUpdatedAt := c.cache.ConfigUpdatedAt()
	err := c.client.WriteConfig(ctx, spec.AdapterName, value)
	metrics.ObserveCommand("write_config", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	c.cache.applyConfigParam(configUpdatedAt, spec, value)
	return nil
}

func (c *TankCommander) ResetConfig(ctx context.Context, mask int32) error {
	if mask < 0 || mask > 0xFFFF {
		return validationError("mask", "must be between 0 and 65535")
	}

	start := time.Now()
	err := c.client.ResetConfig(ctx, mask)
	metrics.ObserveCommand("reset_config", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	// Defaults are known only to the adapter/ESP32, so refresh the full config
	// snapshot in the background instead of guessing values.
	go c.refreshConfig()
	return nil
}

func (c *TankCommander) refreshConfig() {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	config, err := c.client.GetConfig(ctx)
	if err != nil {
		slog.Warn("cannot refresh config after reset", "error", err)
		return
	}
	c.cache.replaceConfig(*config, time.Now())
}

func (c *TankCommander) NotifyEnergy(ctx context.Context, watts int32) error {
	start := time.Now()
	err := c.client.NotifyEnergy(ctx, watts)
	metrics.ObserveCommand("notify_energy", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	return nil
}
