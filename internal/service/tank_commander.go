package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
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

	// mu guards debugPrevious: the policy captured before the debug override took
	// over, so ReleaseDebugOverride can restore it.
	mu            sync.Mutex
	debugPrevious []string
}

func NewTankCommander(client grpcclient.Client, cache *TankService) *TankCommander {
	return &TankCommander{client: client, cache: cache}
}

// RefreshRules performs an on-demand WATER_TANK_RULE_STATE read, installs the
// snapshot in the cache and returns it. Rules are not streamed: the REST API
// (GET /api/v1/watertank/rules) and the UI pull them only when asked, and the
// command path falls back to this read when its cache is still cold.
func (c *TankCommander) RefreshRules(ctx context.Context) ([]models.RuleStatus, error) {
	rules, err := c.client.GetRules(ctx)
	if err != nil {
		return nil, classifyUpstreamRead(err)
	}
	c.cache.replaceRules(rules, time.Now())
	return rules, nil
}

func (c *TankCommander) SetRuleEnabled(ctx context.Context, name string, enabled bool) error {
	spec, ok := models.LookupRule(name)
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownRule, strings.TrimSpace(name))
	}

	rules, rulesUpdatedAt := c.cache.RulesSnapshot()
	if len(rules) < models.RuleCount() {
		// Rules are no longer streamed, so a cold cache means the UI has not
		// refreshed yet; pull the current snapshot on demand before editing the
		// policy mask.
		if _, err := c.RefreshRules(ctx); err != nil {
			return ErrRulesUnavailable
		}
		rules, rulesUpdatedAt = c.cache.RulesSnapshot()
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
	if !enabled {
		c.cache.applyRuleStopped(spec.Name)
		return nil
	}
	if !spec.OneShot {
		return nil
	}

	// A one-shot that already completed (or was cancelled) stays latched off
	// when its bit is merely re-sent in the policy mask, so an explicit trigger
	// is what actually starts the run. The mask holds only this rule, so it can
	// never touch an aggregator bit.
	start = time.Now()
	err = c.client.TriggerRules(ctx, []string{spec.Name})
	metrics.ObserveCommand("trigger_rule", err, time.Since(start).Seconds())
	if err != nil {
		slog.Warn("cannot trigger one-shot rule", "rule", spec.Name, "error", err)
		return classifyUpstreamWrite(err)
	}

	c.cache.applyRuleStarted(spec.Name)
	go c.refreshRules()
	return nil
}

func (c *TankCommander) refreshRules() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Give the controller a moment to process the command and update its active
	// rule mask before reading it back.
	time.Sleep(500 * time.Millisecond)

	rules, err := c.client.GetRules(ctx)
	if err != nil {
		slog.Warn("cannot refresh rules after one-shot trigger", "error", err)
		return
	}
	c.cache.replaceRules(rules, time.Now())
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

// defaultRulePolicy is the controller's compiled boot policy (mask 0x0073), used
// by ReleaseDebugOverride when no previous policy was captured.
var defaultRulePolicy = []string{
	"MIN_TEMPERATURE",
	"HIGH_PRODUCTION_YIELD",
	"LOW_TEMPERATURE_BOOST",
	"HEAT_PUMP_CONTROL",
	"BOILER_CONTROL",
}

// ApplyDebugOverride hands the boiler and the heat-pump relay to DebugRule: it
// writes the raw pot step and relay state (holding registers 256/257) and then
// sets the enabled policy to DEBUG_OVERRIDE alone. The controller disables every
// other rule when it receives that single-bit mask, so the hardware follows the
// debug values only. The previously enabled rules are remembered so
// ReleaseDebugOverride can restore them.
func (c *TankCommander) ApplyDebugOverride(ctx context.Context, potStep int32, relay bool) error {
	if potStep < 0 || potStep > 255 {
		return validationError("potStep", "must be between 0 and 255")
	}

	previous, err := c.enabledRuleNames(ctx)
	if err != nil {
		return err
	}

	relayValue := int32(0)
	if relay {
		relayValue = 1
	}
	if err := c.WriteConfig(ctx, models.DebugGroup, models.DebugPotStepParam, potStep); err != nil {
		return err
	}
	if err := c.WriteConfig(ctx, models.DebugGroup, models.DebugRelayParam, relayValue); err != nil {
		return err
	}

	start := time.Now()
	setErr := c.client.SetRules(ctx, []string{models.DebugRuleName})
	metrics.ObserveCommand("set_rule", setErr, time.Since(start).Seconds())
	if setErr != nil {
		return classifyUpstreamWrite(setErr)
	}

	c.mu.Lock()
	c.debugPrevious = previous
	c.mu.Unlock()

	go c.refreshRules()
	return nil
}

// ReleaseDebugOverride restores the policy that was enabled before the debug
// override took over (falling back to the compiled boot policy). That stops
// DebugRule and re-enables the automation rules.
func (c *TankCommander) ReleaseDebugOverride(ctx context.Context) error {
	c.mu.Lock()
	target := append([]string(nil), c.debugPrevious...)
	c.mu.Unlock()
	if len(target) == 0 {
		target = append([]string(nil), defaultRulePolicy...)
	}

	start := time.Now()
	err := c.client.SetRules(ctx, target)
	metrics.ObserveCommand("set_rule", err, time.Since(start).Seconds())
	if err != nil {
		return classifyUpstreamWrite(err)
	}

	c.mu.Lock()
	c.debugPrevious = nil
	c.mu.Unlock()

	go c.refreshRules()
	return nil
}

// enabledRuleNames returns the canonical names of the currently enabled rules,
// reading the snapshot on demand when the cache is still cold.
func (c *TankCommander) enabledRuleNames(ctx context.Context) ([]string, error) {
	rules, _ := c.cache.RulesSnapshot()
	if len(rules) < models.RuleCount() {
		if _, err := c.RefreshRules(ctx); err != nil {
			return nil, err
		}
		rules, _ = c.cache.RulesSnapshot()
	}

	names := make([]string, 0, len(rules))
	for _, rule := range rules {
		if !rule.IsEnabled {
			continue
		}
		name := rule.Name
		if spec, ok := models.LookupRule(rule.Name); ok {
			name = spec.Name
		}
		names = append(names, name)
	}
	return names, nil
}
