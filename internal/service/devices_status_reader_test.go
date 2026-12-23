package service

import (
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
)

func TestNextBackoff(t *testing.T) {
	retry := config.RetryConfig{InitialBackoff: time.Second, MaxBackoff: 30 * time.Second, Multiplier: 2}

	if got := nextBackoff(retry.InitialBackoff, retry); got != 2*time.Second {
		t.Errorf("nextBackoff(min) = %v, want 2s", got)
	}
	if got := nextBackoff(retry.MaxBackoff, retry); got != retry.MaxBackoff {
		t.Errorf("nextBackoff(max) = %v, want %v", got, retry.MaxBackoff)
	}
}

func TestHandleTankStatus(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleTankStatus(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_STATUS,
		Value:        `{"top":{"temperature":21.3,"status":"LOW"},"bottom":{"temperature":21.3,"status":"LOW"},"heatPump":{"relayOn":true,"requestCount":2},"boiler":{"setpoint":90,"givenToBoiler":55},"heatingProgress":42}`,
	})

	select {
	case status := <-reader.Status:
		if status.Top.Temperature != 21.3 || status.Top.Status != "LOW" {
			t.Errorf("top = %+v", status.Top)
		}
		if !status.HeatPump.RelayOn || status.HeatPump.RequestCount != 2 {
			t.Errorf("heat pump = %+v", status.HeatPump)
		}
		if status.Boiler.Setpoint != 90 || status.Boiler.GivenToBoiler != 55 {
			t.Errorf("boiler = %+v", status.Boiler)
		}
		if status.HeatingProgress != 42 {
			t.Errorf("heating progress = %d, want 42", status.HeatingProgress)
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

// The adapter reports CURRENT_POWER as a string formatted like the Java Float
// behind it ("956.0"), which is the format the real meters emit.
func TestHandleCurrentPowerWithFloatValue(t *testing.T) {
	cases := []struct {
		raw   string
		watts int32
	}{
		{raw: "956.0", watts: 956},
		{raw: "970.4", watts: 970},
		{raw: "-700.5", watts: -701},
	}

	for _, tc := range cases {
		reader := NewStatusReader(nil)

		reader.handleCurrentPower(&rs485.Response{
			FunctionName: rs485.DeviceFunction_CURRENT_POWER,
			Value:        tc.raw,
		})

		select {
		case watts := <-reader.PowerBalance:
			if watts != tc.watts {
				t.Errorf("raw %q: watts = %d, want %d", tc.raw, watts, tc.watts)
			}
		default:
			t.Fatalf("raw %q: power balance was not published", tc.raw)
		}
	}
}

func TestHandleCurrentPowerDropsUnparsableValue(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleCurrentPower(&rs485.Response{
		FunctionName: rs485.DeviceFunction_CURRENT_POWER,
		Value:        "not-a-number",
	})

	select {
	case watts := <-reader.PowerBalance:
		t.Errorf("unexpected power balance published: %d", watts)
	default:
		// expected: unparsable input is logged and dropped
	}
}

func TestHandleMalformedTankStatus(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleTankStatus(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_STATUS,
		Value:        "not-json",
	})

	select {
	case status := <-reader.Status:
		t.Errorf("unexpected status published: %+v", status)
	default:
		// expected: malformed input is logged and dropped
	}
}

func TestHandleConfigGroup(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleConfigGroup(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG,
		Value:        `{"trigger":35,"target":45}`,
	})

	select {
	case config := <-reader.Config:
		if config.MinTemp.Trigger != 35 || config.MinTemp.Target != 45 {
			t.Errorf("minTemp = %+v", config.MinTemp)
		}
	default:
		t.Fatal("config was not published")
	}
}

func TestHandleHotWaterBoostConfig(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleConfigGroup(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG,
		Value:        `{"target":65}`,
	})

	select {
	case config := <-reader.Config:
		if config.HotWaterBoost.Target != 65 {
			t.Errorf("hotWaterBoost = %+v", config.HotWaterBoost)
		}
	default:
		t.Fatal("config was not published")
	}
}

func TestHandleSystemConfig(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleConfigGroup(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG,
		Value:        `{"topSensorOffset":5,"bottomSensorOffset":-3,"logLevel":4}`,
	})

	select {
	case config := <-reader.Config:
		if config.System.TopSensorOffset != 5 || config.System.BottomSensorOffset != -3 || config.System.LogLevel != 4 {
			t.Errorf("system = %+v", config.System)
		}
	default:
		t.Fatal("config was not published")
	}
}

func TestNewStatusQueryUsesCurrentApi(t *testing.T) {
	reader := NewStatusReader(nil)
	query := reader.newStatusQuery()

	if len(query.Request) != 2 {
		t.Fatalf("device requests = %d, want 2", len(query.Request))
	}

	want := []rs485.DeviceFunction{
		rs485.DeviceFunction_WATER_TANK_STATUS,
		rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG,
		rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG,
		rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG,
		rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG,
		rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG,
		rs485.DeviceFunction_WATER_TANK_BOILER_CFG,
		rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG,
	}

	reads := query.Request[0].ReadRequests
	if len(reads) != len(want) {
		t.Fatalf("water tank reads = %d, want %d", len(reads), len(want))
	}
	for i, function := range want {
		if reads[i].FunctionName != function {
			t.Errorf("read %d = %v, want %v", i, reads[i].FunctionName, function)
		}
	}
	if function := query.Request[1].ReadRequests[0].FunctionName; function != rs485.DeviceFunction_CURRENT_POWER {
		t.Errorf("energy read = %v, want CURRENT_POWER", function)
	}
}
