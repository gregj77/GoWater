package service

import (
	"testing"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
)

func TestNextBackoff(t *testing.T) {
	if got := nextBackoff(minReconnectBackoff); got != 2*time.Second {
		t.Errorf("nextBackoff(min) = %v, want 2s", got)
	}
	if got := nextBackoff(maxReconnectBackoff); got != maxReconnectBackoff {
		t.Errorf("nextBackoff(max) = %v, want %v", got, maxReconnectBackoff)
	}
}

func TestHandleTankStatus(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleTankStatus(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS,
		Value:        `{"top":{"temperature":21.3,"status":"LOW"},"bottom":{"temperature":21.3,"status":"LOW"},"boiler":{"outputTemperature":90,"isRelayOn":true}}`,
	})

	select {
	case status := <-reader.Status:
		if status.Top.Temperature != 21.3 || status.Top.Status != "LOW" {
			t.Errorf("top = %+v", status.Top)
		}
	default:
		t.Fatal("status was not published")
	}
}

func TestHandleCurrentPower(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleCurrentPower(&rs485.Response{
		FunctionName: rs485.DeviceFunction_CURRENT_POWER,
		Value:        "150",
	})

	select {
	case watts := <-reader.PowerBalance:
		if watts != 150 {
			t.Errorf("watts = %d, want 150", watts)
		}
	default:
		t.Fatal("power balance was not published")
	}
}

func TestHandleMalformedJSONDoesNotPanic(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleTankStatus(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS,
		Value:        "not-json",
	})

	select {
	case status := <-reader.Status:
		t.Errorf("unexpected status published: %+v", status)
	default:
		// expected: malformed input is logged and dropped
	}
}