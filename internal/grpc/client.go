// Package grpcclient jest cienkim wrapperem nad generowanym SDK
// grpc2modbus-sdk-go. Udostępnia typowane operacje odczytu/zapisu używane
// przez REST API (Faza A/B) i scheduler (Faza D), bez wyciekania typów proto.
package grpcclient

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gregj77/GoWater/internal/models"
	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
)

const (
	deviceWaterTank = "WaterTank"
	deviceMainMeter = "MainMeter"

	defaultRequestTimeout = 10 * time.Second
)

// Client to zestaw operacji na adapterze potrzebnych aplikacji.
type Client interface {
	GetStatus(ctx context.Context) (*models.WaterTankStatus, error)
	GetEnergy(ctx context.Context) (int32, error)
	GetRules(ctx context.Context) ([]models.RuleStatus, error)
	GetConfig(ctx context.Context) (*models.WaterTankConfig, error)

	SetBoiler(ctx context.Context, setpoint string) error
	SetHeatPump(ctx context.Context, on bool) error
	SetRules(ctx context.Context, rules []string) error
	WriteConfig(ctx context.Context, paramName string, value int32) error
	ResetConfig(ctx context.Context, mask int32) error
	NotifyEnergy(ctx context.Context, watts int32) error
}

type client struct {
	modbus rs485.ModbusDeviceServiceClient
}

// New tworzy wrapper na wygenerowanym kliencie SDK.
func New(modbus rs485.ModbusDeviceServiceClient) Client {
	return &client{modbus: modbus}
}

func (c *client) GetStatus(ctx context.Context) (*models.WaterTankStatus, error) {
	raw, err := c.readOnce(ctx, deviceWaterTank, rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS)
	if err != nil {
		return nil, err
	}

	var status models.WaterTankStatus
	if err := json.Unmarshal([]byte(raw), &status); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS, err)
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

func (c *client) GetRules(ctx context.Context) ([]models.RuleStatus, error) {
	activeRaw, err := c.readOnce(ctx, deviceWaterTank, rs485.DeviceFunction_WATER_TANK_ACTIVE_RULES)
	if err != nil {
		return nil, err
	}
	enabledRaw, err := c.readOnce(ctx, deviceWaterTank, rs485.DeviceFunction_WATER_TANK_ENABLED_RULES)
	if err != nil {
		return nil, err
	}

	var active, enabled []models.RuleStatus
	if err := json.Unmarshal([]byte(activeRaw), &active); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rs485.DeviceFunction_WATER_TANK_ACTIVE_RULES, err)
	}
	if err := json.Unmarshal([]byte(enabledRaw), &enabled); err != nil {
		return nil, fmt.Errorf("decode %s: %w", rs485.DeviceFunction_WATER_TANK_ENABLED_RULES, err)
	}

	return models.MergeRules(active, enabled), nil
}

func (c *client) GetConfig(ctx context.Context) (*models.WaterTankConfig, error) {
	var config models.WaterTankConfig

	groups := []struct {
		function rs485.DeviceFunction
		target   any
	}{
		{rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG, &config.MinTemp},
		{rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG, &config.HighProd},
		{rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG, &config.LowTempBoost},
		{rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG, &config.Display},
		{rs485.DeviceFunction_WATER_TANK_BOILER_CFG, &config.Boiler},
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

func (c *client) SetBoiler(ctx context.Context, setpoint string) error {
	value, ok := rs485.BoilerSetpoint_value[setpoint]
	if !ok {
		return fmt.Errorf("unknown boiler setpoint %q", setpoint)
	}

	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_CONTROL_WATER_TEMPERATURE,
		Payload:    &rs485.Command_BoilerSetpoint{BoilerSetpoint: rs485.BoilerSetpoint(value)},
	})
}

func (c *client) SetHeatPump(ctx context.Context, on bool) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_HEAT_PUMP_OVERRIDE,
		Payload:    &rs485.Command_BoolPayload{BoolPayload: on},
	})
}

func (c *client) SetRules(ctx context.Context, rules []string) error {
	return c.write(ctx, &rs485.Command{
		DeviceName: deviceWaterTank,
		Command:    rs485.DeviceCommand_UPDATE_WATER_TANK_RULES,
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
	ctx, cancel := withDefaultTimeout(ctx)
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
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	response, err := c.modbus.WriteDeviceCommand(ctx, command)
	if err != nil {
		return fmt.Errorf("write %s: %w", command.GetCommand(), err)
	}
	if response == nil || response.Success == nil {
		return fmt.Errorf("write %s: missing success flag", command.GetCommand())
	}
	if !response.GetSuccess() {
		return fmt.Errorf("write %s rejected: %s", command.GetCommand(), response.GetMessage())
	}

	return nil
}

func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultRequestTimeout)
}
