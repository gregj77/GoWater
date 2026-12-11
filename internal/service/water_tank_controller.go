package service

import (
	"context"
	"log/slog"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"google.golang.org/grpc"
)

// defaultEnergyForwardInterval is used when no interval is configured.
const defaultEnergyForwardInterval = 45 * time.Second

// maxMissedEnergyIntervals is how many consecutive missing meter readings are
// bridged with a neutral balance before the controller stops notifying.
const maxMissedEnergyIntervals = 5

// EnergyCommandClient is the single SDK call the forwarder needs, kept narrow so
// it can be faked in tests.
type EnergyCommandClient interface {
	WriteDeviceCommand(ctx context.Context, in *rs485.Command, opts ...grpc.CallOption) (*rs485.CommandResponse, error)
}

// energyGuard tracks how many consecutive intervals passed without a reading and
// decides whether the fail-safe neutral balance should still be sent.
type energyGuard struct {
	grace  int
	missed int
}

// onReading resets the miss counter; any reading gives the meter a fresh chance.
func (g *energyGuard) onReading() {
	g.missed = 0
}

// onSilentTick records one interval without a reading and reports whether a
// neutral balance should be sent to keep the controller link alive.
func (g *energyGuard) onSilentTick() bool {
	g.missed++
	return g.missed <= g.grace
}

// WaterTankController forwards the meter's energy balance to the ESP32.
//
// A reading is forwarded as soon as it arrives. If the meter goes quiet, the
// forwarder keeps the link alive by sending a neutral 0 W balance for up to
// grace consecutive intervals and then stops; any new reading resets the miss
// counter. It ticks at the configured energy read interval.
type WaterTankController struct {
	client       EnergyCommandClient
	powerBalance <-chan int32
	interval     time.Duration
	grace        int
}

func NewWaterTankController(client EnergyCommandClient, powerBalance <-chan int32, interval time.Duration) *WaterTankController {
	if interval <= 0 {
		interval = defaultEnergyForwardInterval
	}
	return &WaterTankController{
		client:       client,
		powerBalance: powerBalance,
		interval:     interval,
		grace:        maxMissedEnergyIntervals,
	}
}

func (w *WaterTankController) Init(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(w.interval)
		defer ticker.Stop()

		guard := &energyGuard{grace: w.grace}
		receivedThisInterval := false

		for {
			select {
			case <-ctx.Done():
				slog.Info("energy forwarder stopping")
				return
			case reading, ok := <-w.powerBalance:
				if !ok {
					slog.Info("energy source closed; forwarder stopping")
					return
				}
				receivedThisInterval = true
				guard.onReading()
				w.notify(ctx, reading)
			case <-ticker.C:
				if receivedThisInterval {
					// A fresh reading already went out during this interval.
					receivedThisInterval = false
					continue
				}
				switch {
				case guard.onSilentTick():
					slog.Warn("no energy reading; sending neutral balance",
						"missed_intervals", guard.missed, "grace", w.grace)
					w.notify(ctx, 0)
				case guard.missed == w.grace+1:
					slog.Warn("energy readings missing too long; stopping notifications",
						"missed_intervals", guard.missed)
				}
			}
		}
	}()
}

func (w *WaterTankController) notify(ctx context.Context, watts int32) {
	cmd := &rs485.Command{
		DeviceName: "WaterTank",
		Command:    rs485.DeviceCommand_NOTIFY_WATER_TANK_WITH_ENERGY_BALANCE,
		Payload:    &rs485.Command_IntPayload{IntPayload: watts},
	}

	res, err := w.client.WriteDeviceCommand(ctx, cmd)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		slog.Warn("cannot send energy balance", "watts", watts, "error", err)
		return
	}
	if res.GetSuccess() {
		slog.Debug("energy balance applied", "watts", watts)
		return
	}
	slog.Warn("adapter rejected energy balance", "watts", watts, "message", res.GetMessage())
}
