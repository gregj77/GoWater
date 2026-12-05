package service

import (
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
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
		FunctionName: rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS,
		Value:        `{"top":{"temperature":21.3,"status":"LOW"},"bottom":{"temperature":21.3,"status":"LOW"},"boiler":{"outputTemperature":90},"heatPump":{"relayOn":true}}`,
	})

	select {
	case status := <-reader.Status:
		if status.Top.Temperature != 21.3 || status.Top.Status != "LOW" {
			t.Errorf("top = %+v", status.Top)
		}
		if !status.HeatPump.RelayOn {
			t.Error("heat pump relay is off")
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

func TestHandleMalformedTankStatus(t *testing.T) {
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

func TestHandleRules(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleRules(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_ACTIVE_RULES,
		Value:        `[{"id":1,"name":"MIN_TEMPERATURE","isActive":true,"isEnabled":null}]`,
	})
	select {
	case rules := <-reader.Rules:
		t.Fatalf("rules published before both sources arrived: %+v", rules)
	default:
	}

	reader.handleRules(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_ENABLED_RULES,
		Value:        `[{"id":1,"name":"MIN_TEMPERATURE","isActive":null,"isEnabled":true},{"id":2,"name":"HIGH_PRODUCTION","isActive":null,"isEnabled":true}]`,
	})

	var rules []models.RuleStatus
	select {
	case rules = <-reader.Rules:
	default:
		t.Fatal("rules was not published after both sources arrived")
	}

	if len(rules) != 2 {
		t.Fatalf("len(rules) = %d, want 2", len(rules))
	}
	if rule := findRule(rules, 1); rule == nil || !rule.IsActive || !rule.IsEnabled {
		t.Errorf("rule 1 = %+v", rule)
	}
	if rule := findRule(rules, 2); rule == nil || rule.IsActive || !rule.IsEnabled {
		t.Errorf("rule 2 = %+v", rule)
	}
}

func TestHandleMalformedRules(t *testing.T) {
	reader := NewStatusReader(nil)

	reader.handleRules(&rs485.Response{
		FunctionName: rs485.DeviceFunction_WATER_TANK_ACTIVE_RULES,
		Value:        "not-json",
	})

	select {
	case rules := <-reader.Rules:
		t.Errorf("unexpected rules published: %+v", rules)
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

func findRule(rules []models.RuleStatus, id int) *models.RuleStatus {
	for i := range rules {
		if rules[i].ID == id {
			return &rules[i]
		}
	}
	return nil
}
