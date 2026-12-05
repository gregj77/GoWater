package service

import (
	"context"
	"encoding/json"
	"github.com/gregj77/GoWater/internal/models"
	"io"
	"log/slog"
	"strconv"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
)

type StatusReader struct {
	PowerBalance <-chan int32
	client       rs485.ModbusDeviceServiceClient
	powerBalance chan int32
}

func NewStatusReader(client rs485.ModbusDeviceServiceClient) *StatusReader {
	ch := make(chan int32, 5)
	return &StatusReader{client: client, PowerBalance: ch, powerBalance: ch}
}

func (s *StatusReader) newStatusQuery() *rs485.Query {
	waterTankStatusRequestDetails := &rs485.Request{
		FunctionName:          rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS,
		ReadIntervalInSeconds: 60,
	}
	waterTankRequest := &rs485.DeviceRequest{
		DeviceName:   "WaterTank",
		ReadRequests: []*rs485.Request{waterTankStatusRequestDetails},
	}
	energyBalanceRequestDetails := &rs485.Request{
		FunctionName:          rs485.DeviceFunction_CURRENT_POWER,
		ReadIntervalInSeconds: 45,
	}
	energyBalanceRequest := &rs485.DeviceRequest{
		DeviceName:   "MainMeter",
		ReadRequests: []*rs485.Request{energyBalanceRequestDetails},
	}

	query := &rs485.Query{
		Request: []*rs485.DeviceRequest{waterTankRequest, energyBalanceRequest},
	}

	return query
}

func (s *StatusReader) ObserveStatusStreamAsync(ctx context.Context) {
	go func() {
		const (
			minBackoff = 1 * time.Second
			maxBackoff = 30 * time.Second
		)
		var currentBackoff = minBackoff

		for {
			stream, err := s.client.SubscribeForDeviceData(ctx, s.newStatusQuery())

			if err != nil {
				if ctx.Err() != nil {
					slog.Info("shutdown requested!")
					return
				}
				if err != nil {
					slog.Warn("cannot subscribe to remote service, retrying...", "err", err, "next_retry", currentBackoff)
				}

				select {
				case <-ctx.Done():
					return
				case <-time.After(currentBackoff):
					currentBackoff = time.Duration(currentBackoff * 2)
					if currentBackoff > maxBackoff {
						currentBackoff = maxBackoff
					}
					continue
				}
			}

			for {
				response, err := stream.Recv()
				if ctx.Err() != nil {
					slog.Info("context closed due to app shutdown")
					return
				}
				if err == io.EOF {
					slog.Warn("remote shutdown, waiting for 30 seconds...", "err", err)
					break
				}
				if err != nil {
					slog.Error("unexpected error, waiting 30 seconds", "err", err)
					break
				}

				switch response.FunctionName {
				case rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS:
					s.handleTankStatus(response)
					break
				case rs485.DeviceFunction_CURRENT_POWER:
					s.handleCurrentEnergyBalance(response)
					break
				}
			}

		}
	}()
}

func (s *StatusReader) handleTankStatus(resp *rs485.Response) {
	var state models.WaterTankStatus
	if err := json.Unmarshal([]byte(resp.GetValue()), &state); err != nil {
		slog.Error("cannot decode JSON", "err", err)
		return
	}
	go s.handleNewTankData(state)
}

func (s *StatusReader) handleCurrentEnergyBalance(response *rs485.Response) {
	val, err := strconv.ParseInt(response.Value, 10, 32)
	if err != nil {
		slog.Error("cannot parse value to float", "value", response.Value, "err", err)
		return
	}
	go s.handleNewEnergyBalance(int32(val))
}

func (s *StatusReader) handleNewTankData(state models.WaterTankStatus) {
	slog.Info("Nowe dane przetworzone", "state", state)
}

func (s *StatusReader) handleNewEnergyBalance(reading int32) {
	slog.Info("current energy balance", "balance", reading)
	select {
	case s.powerBalance <- reading:
	default:
		slog.Debug("power balance channel full")
	}
}
