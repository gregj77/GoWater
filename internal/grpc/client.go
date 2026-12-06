// Package grpcclient jest cienkim wrapperem nad generowanym SDK
// grpc2modbus-sdk-go. Udostępnia typowane operacje odczytu/zapisu używane
// przez REST API (Faza A/B) i scheduler (Faza D), bez wyciekania typów proto.
package grpcclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	deviceWaterTank = "WaterTank"
	deviceMainMeter = "MainMeter"

	defaultRequestTimeout = 30 * time.Second
)

var (
	// ErrWriteRejected means the adapter processed the command but reported
	// success=false.
	ErrWriteRejected = errors.New("adapter rejected command")
	// ErrWriteUnavailable means the adapter was temporarily unreachable.
	ErrWriteUnavailable = errors.New("adapter unavailable")
	// ErrWriteTimeout means the adapter did not respond before the deadline.
	ErrWriteTimeout = errors.New("adapter timeout")
)

// Option customizes the gRPC client wrapper.
type Option func(*client)

// WithWriteRetry configures bounded retries for write commands.
func WithWriteRetry(retry config.RetryConfig) Option {
	return func(c *client) {
		c.writeRetry = retry
	}
}

// WithRequestTimeout overrides the per-call deadline used when the caller's
// context carries none. The adapter staggers subscription start times
// (introduceInitialDelay), so on-demand reads can legitimately take several
// seconds before the first datum arrives.
func WithRequestTimeout(timeout time.Duration) Option {
	return func(c *client) {
		if timeout > 0 {
			c.requestTimeout = timeout
		}
	}
}

// Client to zestaw operacji na adapterze potrzebnych aplikacji.
type Client interface {
	GetStatus(ctx context.Context) (*models.WaterTankStatus, error)
	GetEnergy(ctx context.Context) (int32, error)
	GetRules(ctx context.Context) ([]models.RuleStatus, error)
	GetConfig(ctx context.Context) (*models.WaterTankConfig, error)

	SetRules(ctx context.Context, rules []string) error
	TriggerRules(ctx context.Context, rules []string) error
	CancelRules(ctx context.Context, rules []string) error
	WriteConfig(ctx context.Context, paramName string, value int32) error
	ResetConfig(ctx context.Context, mask int32) error
	NotifyEnergy(ctx context.Context, watts int32) error
}

type client struct {
	modbus         rs485.ModbusDeviceServiceClient
	writeRetry     config.RetryConfig
	requestTimeout time.Duration
}

// New tworzy wrapper na wygenerowanym kliencie SDK.
func New(modbus rs485.ModbusDeviceServiceClient, opts ...Option) Client {
	c := &client{
		modbus:         modbus,
		writeRetry:     defaultWriteRetry(),
		requestTimeout: defaultRequestTimeout,
	}
	for _, opt := range opts {
		opt(c)
	}
	c.writeRetry = normalizeWriteRetry(c.writeRetry)
	if c.requestTimeout <= 0 {
		c.requestTimeout = defaultRequestTimeout
	}
	return c
}

func defaultWriteRetry() config.RetryConfig {
	return config.RetryConfig{
		MaxAttempts:    4,
		InitialBackoff: time.Second,
		MaxBackoff:     10 * time.Second,
		Multiplier:     2,
	}
}

func normalizeWriteRetry(retry config.RetryConfig) config.RetryConfig {
	if retry.MaxAttempts <= 0 {
		retry.MaxAttempts = 1
	}
	if retry.InitialBackoff <= 0 {
		retry.InitialBackoff = 100 * time.Millisecond
	}
	if retry.MaxBackoff < retry.InitialBackoff {
		retry.MaxBackoff = retry.InitialBackoff
	}
	if retry.Multiplier < 1 {
		retry.Multiplier = 1
	}
	return retry
}

func (c *client) GetStatus(ctx context.Context) (*models.WaterTankStatus, error) {
	raw, err := c.readOnce(ctx, deviceWaterTank, rs485.DeviceFunction_WATER_TANK_STATUS)
	if err != nil {
		return nil, err
	}

	var status models.WaterTankStatus
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rs485.DeviceFunction_WATER_TANK_STATUS, err)
	}
	return &status, nil
}

func (c *client) GetEnergy(ctx context.Context) (int32, error) {
	raw, err := c.readOnce(ctx, deviceMainMeter, rs485.DeviceFunction_CURRENT_POWER)
	if err != nil {
		return 0, err
	}

	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse %s value %q: %w", rs485.DeviceFunction_CURRENT_POWER, raw, err)
	}
	return int32(value), nil
}

// GetRules reads WATER_TANK_RULE_STATE: a single frame (input registers 6..23)
// carrying the running and enabled policy masks plus the per-rule lifecycle
// state. It flattens the response into one RuleStatus per rule.
func (c *client) GetRules(ctx context.Context) ([]models.RuleStatus, error) {
	raw, err := c.readOnce(ctx, deviceWaterTank, rs485.DeviceFunction_WATER_TANK_RULE_STATE)
	if err != nil {
		return nil, err
	}

	var response models.RuleStateResponse
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rs485.DeviceFunction_WATER_TANK_RULE_STATE, err)
	}
	return response.Rules(), nil
}

func (c *client) GetConfig(ctx context.Context) (*models.WaterTankConfig, error) {
	var config models.WaterTankConfig

	groups := []struct {
		function rs485.DeviceFunction
		target   any
	}{
		{rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG, &config.MinTemp},
		{rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG, &config.HighProd},
		{rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG, &config.HotWaterBoost},
		{rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG, &config.LowTempBoost},
		{rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG, &config.Display},
		{rs485.DeviceFunction_WATER_TANK_BOILER_CFG, &config.Boiler},
		{rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG, &config.System},
	}

	for _, group := range groups {
		raw, err := c.readOnce(ctx, deviceWaterTank, group.function)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), group.target); err != nil {
			return nil, fmt.Errorf("decode %s: %w", group.function, err)
		}
	}

	return &config, nil
}

func (c *client) SetRules(ctx context.Context, rules []string) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_UPDATE_WATER_TANK_RULES,
		Payload:    &rs485.Command_Items{Items: &rs485.StringList{Item: rules}},
	})
}

// TriggerRules starts the given rules now (CMD_TRIGGER_RULE, enabling them if
// needed). This is the only way to re-run a one-shot rule: re-sending the
// enabled mask leaves an already-enabled rule completely untouched, so a rule
// that completed or was cancelled stays latched off. Keep the mask to the rules
// you actually mean - a trigger containing an aggregator bit re-enables it.
func (c *client) TriggerRules(ctx context.Context, rules []string) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_TRIGGER_WATER_TANK_RULES,
		Payload:    &rs485.Command_Items{Items: &rs485.StringList{Item: rules}},
	})
}

// CancelRules stops the given rules but keeps them enabled (CMD_CANCEL_RULE):
// the rule goes Idle and the enabled bit stays set.
func (c *client) CancelRules(ctx context.Context, rules []string) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_CANCEL_WATER_TANK_RULES,
		Payload:    &rs485.Command_Items{Items: &rs485.StringList{Item: rules}},
	})
}

func (c *client) WriteConfig(ctx context.Context, paramName string, value int32) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_WRITE_WATER_TANK_CFG,
		Payload: &rs485.Command_ConfigWrite{ConfigWrite: &rs485.ConfigWrite{
			ParamName: paramName,
			Value:     value,
		}},
	})
}

func (c *client) ResetConfig(ctx context.Context, mask int32) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_RESET_WATER_TANK_CFG,
		Payload:    &rs485.Command_IntPayload{IntPayload: mask},
	})
}

func (c *client) NotifyEnergy(ctx context.Context, watts int32) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_NOTIFY_WATER_TANK_WITH_ENERGY_BALANCE,
		Payload:    &rs485.Command_IntPayload{IntPayload: watts},
	})
}

// readOnce wykonuje jednorazowy odczyt (readIntervalInSeconds=0) i zwraca
// surową wartość pierwszej odpowiedzi o żądanej funkcji.
func (c *client) readOnce(ctx context.Context, device string, function rs485.DeviceFunction) (string, error) {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	query := &rs485.Query{Request: []*rs485.DeviceRequest{{
		DeviceName: device,
		ReadRequests: []*rs485.Request{{
			FunctionName:          function,
			ReadIntervalInSeconds: 0,
		}},
	}}}

	stream, err := c.modbus.SubscribeForDeviceData(ctx, query)
	if err != nil {
		return "", fmt.Errorf("subscribe %s: %w", function, err)
	}
	defer func() { _ = stream.CloseSend() }()

	for {
		response, err := stream.Recv()
		if err != nil {
			return "", fmt.Errorf("receive %s: %w", function, err)
		}
		if response.GetFunctionName() != function {
			continue
		}
		return response.GetValue(), nil
	}
}

func (c *client) write(ctx context.Context, command *rs485.Command) error {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	var lastErr error
	backoff := c.writeRetry.InitialBackoff

	for attempt := 1; attempt <= c.writeRetry.MaxAttempts; attempt++ {
		lastErr = c.writeOnce(ctx, command)
		if lastErr == nil {
			return nil
		}
		if !errors.Is(lastErr, ErrWriteUnavailable) || attempt == c.writeRetry.MaxAttempts {
			return lastErr
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return lastErr
		case <-timer.C:
		}

		backoff = nextWriteBackoff(backoff, c.writeRetry)
	}

	return lastErr
}

func (c *client) writeOnce(ctx context.Context, command *rs485.Command) error {
	response, err := c.modbus.WriteDeviceCommand(ctx, command)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded), status.Code(err) == codes.DeadlineExceeded:
			return fmt.Errorf("%w: write %s: %v", ErrWriteTimeout, command.GetCommand(), err)
		case status.Code(err) == codes.Unavailable:
			return fmt.Errorf("%w: write %s: %v", ErrWriteUnavailable, command.GetCommand(), err)
		default:
			return fmt.Errorf("write %s: %w", command.GetCommand(), err)
		}
	}
	if response == nil || response.Success == nil {
		return fmt.Errorf("write %s: missing success flag", command.GetCommand())
	}
	if !response.GetSuccess() {
		return fmt.Errorf("%w: write %s: %s", ErrWriteRejected, command.GetCommand(), response.GetMessage())
	}

	return nil
}

func nextWriteBackoff(current time.Duration, retry config.RetryConfig) time.Duration {
	next := time.Duration(float64(current) * retry.Multiplier)
	if next <= current {
		next = current * 2
	}
	if next > retry.MaxBackoff {
		return retry.MaxBackoff
	}
	return next
}

func (c *client) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.requestTimeout)
}
