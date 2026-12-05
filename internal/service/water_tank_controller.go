package service

import (
	"context"
	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"log/slog"
)

type WaterTankController struct {
	client       rs485.ModbusDeviceServiceClient
	powerBalance <-chan int32
}

func NewWaterTankController(client rs485.ModbusDeviceServiceClient, powerBalance <-chan int32) *WaterTankController {
	return &WaterTankController{
		client:       client,
		powerBalance: powerBalance,
	}
}

func (w *WaterTankController) Init(ctx context.Context) {
	go func() {
		for {

			var cmd *rs485.Command = nil
			select {
			case reading := <-w.powerBalance:
				slog.Debug("energy balance received", "watts", reading)
				cmd = &rs485.Command{
					DeviceName: "WaterTank",
					Command:    rs485.DeviceCommand_NOTIFY_WATER_TANK_WITH_ENERGY_BALANCE,
					Payload:    &rs485.Command_IntPayload{IntPayload: reading},
				}
				break
			}

			if cmd != nil {
				res, err := w.client.WriteDeviceCommand(ctx, cmd)
				if ctx.Err() != nil {
					slog.Info("shutdown requested")
					return
				}
				if err != nil {
					slog.Warn("error sending command ")
					continue
				}

				if *res.Success {
					slog.Debug("energy balance applied", "watts", cmd.GetIntPayload())
				} else {
					slog.Warn("failed to send command", "responseMsg", *res.Message)
				}

			}

		}
	}()
}
