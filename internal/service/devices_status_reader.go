package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"google.golang.org/grpc"
)

// ModbusClient is the narrow interface required by StatusReader. It is
// satisfied by rs485.ModbusDeviceServiceClient and can be faked in tests.
type ModbusClient interface {
	SubscribeForDeviceData(ctx context.Context, query *rs485.Query, opts ...grpc.CallOption) (grpc.ServerStreamingClient[rs485.Response], error)
}

func defaultReadRetry() config.RetryConfig {
	return config.RetryConfig{
		MaxAttempts:    0, // infinite for the long-lived stream
		InitialBackoff: time.Second,
		MaxBackoff:     30 * time.Second,
		Multiplier:     2,
	}
}

func normalizeReadRetry(retry config.RetryConfig) config.RetryConfig {
	if retry.InitialBackoff <= 0 {
		retry.InitialBackoff = time.Second
	}
	if retry.MaxBackoff < retry.InitialBackoff {
		retry.MaxBackoff = retry.InitialBackoff
	}
	if retry.Multiplier < 1 {
		retry.Multiplier = 1
	}
	return retry
}

func defaultReadIntervals() config.ReadIntervals {
	return config.ReadIntervals{
		Status: 60 * time.Second,
		Energy: 45 * time.Second,
		Rules:  600 * time.Second,
		Config: 600 * time.Second,
	}
}

type StatusReader struct {
	PowerBalance <-chan int32
	Energy       <-chan int32
	Status       <-chan models.WaterTankStatus
	Config       <-chan models.WaterTankConfig

	client       ModbusClient
	intervals    config.ReadIntervals
	retry        config.RetryConfig
	powerBalance chan int32
	energy       chan int32
	status       chan models.WaterTankStatus
	config       chan models.WaterTankConfig

	waterTankConfig models.WaterTankConfig
}

func NewStatusReader(client ModbusClient, intervals ...config.ReadIntervals) *StatusReader {
	interval := defaultReadIntervals()
	if len(intervals) > 0 {
		interval = intervals[0]
	}
	return newStatusReader(client, interval, defaultReadRetry())
}

// NewStatusReaderWithRetry is the production constructor that wires the
// configured read retry/backoff policy into the long-lived stream loop.
func NewStatusReaderWithRetry(client ModbusClient, intervals config.ReadIntervals, retry config.RetryConfig) *StatusReader {
	return newStatusReader(client, intervals, retry)
}

func newStatusReader(client ModbusClient, interval config.ReadIntervals, retryConfig config.RetryConfig) *StatusReader {
	retryConfig = normalizeReadRetry(retryConfig)

	powerBalance := make(chan int32, 5)
	energy := make(chan int32, 5)
	status := make(chan models.WaterTankStatus, 5)
	config := make(chan models.WaterTankConfig, 5)

	return &StatusReader{
		PowerBalance: powerBalance,
		Energy:       energy,
		Status:       status,
		Config:       config,
		client:       client,
		intervals:    interval,
		retry:        retryConfig,
		powerBalance: powerBalance,
		energy:       energy,
		status:       status,
		config:       config,
	}
}

func (s *StatusReader) newStatusQuery() *rs485.Query {
	waterTankRequests := []*rs485.Request{
		{FunctionName: rs485.DeviceFunction_WATER_TANK_STATUS, ReadIntervalInSeconds: uint32(s.intervals.Status.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_BOILER_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
		{FunctionName: rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG, ReadIntervalInSeconds: uint32(s.intervals.Config.Seconds())},
	}

	energyRequests := []*rs485.Request{
		{FunctionName: rs485.DeviceFunction_CURRENT_POWER, ReadIntervalInSeconds: uint32(s.intervals.Energy.Seconds())},
	}

	return &rs485.Query{
		Request: []*rs485.DeviceRequest{
			{DeviceName: "WaterTank", ReadRequests: waterTankRequests},
			{DeviceName: "MainMeter", ReadRequests: energyRequests},
		},
	}
}

// ObserveStatusStreamAsync runs the reconnect loop in one goroutine. It retries
// endlessly on subscribe errors, stream errors and EOF, with exponential backoff.
func (s *StatusReader) ObserveStatusStreamAsync(ctx context.Context) {
	go func() {
		backoff := s.retry.InitialBackoff

		for {
			if ctx.Err() != nil {
				return
			}

			stream, err := s.client.SubscribeForDeviceData(ctx, s.newStatusQuery())
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Warn("cannot subscribe to remote service, retrying...", "error", err, "backoff", backoff)
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
				}
				backoff = nextBackoff(backoff, s.retry)
				continue
			}

			// reset backoff after a successful subscription
			backoff = s.retry.InitialBackoff

			err = s.consumeStream(ctx, stream)
			_ = stream.CloseSend()

			if ctx.Err() != nil {
				return
			}

			slog.Warn("remote stream broken, reconnecting...", "error", err, "backoff", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = nextBackoff(backoff, s.retry)
		}
	}()
}

func nextBackoff(current time.Duration, retry config.RetryConfig) time.Duration {
	next := time.Duration(float64(current) * retry.Multiplier)
	if next <= current {
		next = current * 2
	}
	if next > retry.MaxBackoff {
		return retry.MaxBackoff
	}
	return next
}

func (s *StatusReader) consumeStream(ctx context.Context, stream grpc.ServerStreamingClient[rs485.Response]) error {
	for {
		response, err := stream.Recv()
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		switch response.FunctionName {
		case rs485.DeviceFunction_WATER_TANK_STATUS:
			s.handleTankStatus(response)
		case rs485.DeviceFunction_CURRENT_POWER:
			s.handleCurrentPower(response)
		case rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG,
			rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG,
			rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG,
			rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG,
			rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG,
			rs485.DeviceFunction_WATER_TANK_BOILER_CFG,
			rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG:
			s.handleConfigGroup(response)
		}
	}
}

func (s *StatusReader) handleTankStatus(response *rs485.Response) {
	var status models.WaterTankStatus
	if err := json.Unmarshal([]byte(response.GetValue()), &status); err != nil {
		slog.Error("cannot decode tank status", "error", err)
		return
	}
	slog.Debug("tank status updated",
		"top_temperature_celsius", status.Top.Temperature,
		"top_status", status.Top.Status,
		"bottom_temperature_celsius", status.Bottom.Temperature,
		"bottom_status", status.Bottom.Status,
		"boiler_setpoint_celsius", status.Boiler.Setpoint,
		"boiler_given_temperature_celsius", status.Boiler.GivenToBoiler,
		"heat_pump_relay_on", status.HeatPump.RelayOn,
		"heat_pump_request_count", status.HeatPump.RequestCount,
		"heating_progress_percent", status.HeatingProgress,
	)
	s.publishStatus(status)
}

func (s *StatusReader) handleCurrentPower(response *rs485.Response) {
	// The adapter sends the reading as a string formatted like the Java Float
	// behind it ("956.0"), so a plain ParseInt would drop every sample.
	watts, err := models.ParseWatts(response.GetValue())
	if err != nil {
		slog.Error("cannot parse current power", "value", response.GetValue(), "error", err)
		return
	}
	slog.Debug("current power updated", "watts", watts)
	s.publishPowerBalance(watts)
}

func (s *StatusReader) handleConfigGroup(response *rs485.Response) {
	value := []byte(response.GetValue())

	switch response.FunctionName {
	case rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG:
		var config models.MinTempConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode min temp config", "error", err)
			return
		}
		s.waterTankConfig.MinTemp = config
	case rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG:
		var config models.HighProdConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode high prod config", "error", err)
			return
		}
		s.waterTankConfig.HighProd = config
	case rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG:
		var config models.HotWaterBoostConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode hot water boost config", "error", err)
			return
		}
		s.waterTankConfig.HotWaterBoost = config
	case rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG:
		var config models.LowTempBoostConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode low temp boost config", "error", err)
			return
		}
		s.waterTankConfig.LowTempBoost = config
	case rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG:
		var config models.DisplayConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode display config", "error", err)
			return
		}
		s.waterTankConfig.Display = config
	case rs485.DeviceFunction_WATER_TANK_BOILER_CFG:
		var config models.BoilerConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode boiler config", "error", err)
			return
		}
		s.waterTankConfig.Boiler = config
	case rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG:
		var config models.SystemConfig
		if err := json.Unmarshal(value, &config); err != nil {
			slog.Error("cannot decode system config", "error", err)
			return
		}
		s.waterTankConfig.System = config
	}

	slog.Debug("config group updated", "group", response.FunctionName.String())
	s.publishConfig(s.waterTankConfig)
}

func (s *StatusReader) publishStatus(status models.WaterTankStatus) {
	select {
	case s.status <- status:
	default:
		slog.Debug("status channel full, dropping")
	}
}

func (s *StatusReader) publishPowerBalance(watts int32) {
	select {
	case s.powerBalance <- watts:
	default:
		slog.Debug("power balance channel full, dropping")
	}
	select {
	case s.energy <- watts:
	default:
		slog.Debug("energy channel full, dropping")
	}
}

func (s *StatusReader) publishConfig(config models.WaterTankConfig) {
	select {
	case s.config <- config:
	default:
		slog.Debug("config channel full, dropping")
	}
}
