package service

import (
	"context"
	"sync"
	"testing"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"google.golang.org/grpc"
)

type fakeEnergyClient struct {
	mu     sync.Mutex
	writes []int32
}

func (f *fakeEnergyClient) WriteDeviceCommand(_ context.Context, in *rs485.Command, _ ...grpc.CallOption) (*rs485.CommandResponse, error) {
	f.mu.Lock()
	f.writes = append(f.writes, in.GetIntPayload())
	f.mu.Unlock()

	success := true
	return &rs485.CommandResponse{Success: &success}, nil
}

func (f *fakeEnergyClient) snapshot() []int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int32(nil), f.writes...)
}

func TestEnergyGuardSendsNeutralThenStops(t *testing.T) {
	guard := &energyGuard{grace: 5}

	for i := 1; i <= 5; i++ {
		if !guard.onSilentTick() {
			t.Fatalf("tick %d: expected a neutral balance within the grace window", i)
		}
	}
	for i := 6; i <= 10; i++ {
		if guard.onSilentTick() {
			t.Fatalf("tick %d: expected notifications to stop after the grace window", i)
		}
	}
}

func TestEnergyGuardResetsOnReading(t *testing.T) {
	guard := &energyGuard{grace: 5}

	for i := 0; i < 5; i++ {
		guard.onSilentTick()
	}
	if guard.onSilentTick() {
		t.Fatal("expected stop after the grace window")
	}

	guard.onReading()
	if !guard.onSilentTick() {
		t.Fatal("a fresh reading must reset the miss counter")
	}
}

func TestEnergyForwarderForwardsReadings(t *testing.T) {
	client := &fakeEnergyClient{}
	readings := make(chan int32, 4)
	controller := NewWaterTankController(client, readings, 20*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	controller.Init(ctx)

	readings <- -700
	waitFor(t, time.Second, func() bool { return containsReading(client.snapshot(), -700) })

	readings <- 250
	waitFor(t, time.Second, func() bool { return containsReading(client.snapshot(), 250) })
}

func TestEnergyForwarderSendsZeroOnSilence(t *testing.T) {
	client := &fakeEnergyClient{}
	readings := make(chan int32, 1)
	controller := NewWaterTankController(client, readings, 15*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	controller.Init(ctx)

	readings <- 100
	waitFor(t, time.Second, func() bool { return containsReading(client.snapshot(), 100) })

	// After the reading the meter goes quiet: expect the neutral fail-safe.
	waitFor(t, 2*time.Second, func() bool { return containsReading(client.snapshot(), 0) })
}

// The meter reports CURRENT_POWER with float formatting ("970.4" is how the
// adapter serialises the java.lang.Float behind it), but what reaches the ESP32
// must be an int: the adapter packs IntPayload as a 32-bit signed balance into
// the tank command registers (1001/1002). A non-int payload would record as 0.
func TestEnergyForwarderSendsWholeWattsForFloatReading(t *testing.T) {
	reader := NewStatusReader(nil)
	client := &fakeEnergyClient{}
	controller := NewWaterTankController(client, reader.PowerBalance, 15*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	controller.Init(ctx)

	reader.handleCurrentPower(&rs485.Response{
		FunctionName: rs485.DeviceFunction_CURRENT_POWER,
		Value:        "970.4",
	})

	waitFor(t, time.Second, func() bool { return containsReading(client.snapshot(), 970) })
}

func containsReading(values []int32, want int32) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition was not met before the deadline")
}
