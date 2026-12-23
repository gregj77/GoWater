package grpcclient

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type fakeServer struct {
	rs485.UnimplementedModbusDeviceServiceServer
	responses     map[rs485.DeviceFunction]string
	failWrite     bool
	writeFailures int
	writeCalls    int
	lastCommand   *rs485.Command
}

func (s *fakeServer) SubscribeForDeviceData(query *rs485.Query, stream grpc.ServerStreamingServer[rs485.Response]) error {
	for _, deviceRequest := range query.Request {
		for _, read := range deviceRequest.ReadRequests {
			value, ok := s.responses[read.FunctionName]
			if !ok {
				continue
			}
			err := stream.Send(&rs485.Response{
				DeviceName:   deviceRequest.DeviceName,
				FunctionName: read.FunctionName,
				Value:        value,
				DataType:     "java.lang.String",
				Unit:         "JSON",
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *fakeServer) WriteDeviceCommand(_ context.Context, command *rs485.Command) (*rs485.CommandResponse, error) {
	s.writeCalls++
	s.lastCommand = command
	if s.writeFailures > 0 {
		s.writeFailures--
		return nil, status.Error(codes.Unavailable, "adapter down")
	}

	success := !s.failWrite
	message := "OK"
	if !success {
		message = "rejected"
	}
	return &rs485.CommandResponse{Success: &success, Message: &message}, nil
}

func newTestClient(t *testing.T, responses map[rs485.DeviceFunction]string) (Client, *fakeServer) {
	t.Helper()
	return newTestClientWithOptions(t, responses)
}

func newTestClientWithOptions(t *testing.T, responses map[rs485.DeviceFunction]string, opts ...Option) (Client, *fakeServer) {
	t.Helper()

	listener := bufconn.Listen(1024 * 1024)
	fake := &fakeServer{responses: responses}

	server := grpc.NewServer()
	rs485.RegisterModbusDeviceServiceServer(server, fake)
	go func() {
		_ = server.Serve(listener)
	}()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("cannot create client: %v", err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})

	return New(rs485.NewModbusDeviceServiceClient(conn), opts...), fake
}

const statusJSON = `{
  "top": {"temperature": 21.3, "status": "LOW"},
  "bottom": {"temperature": 21.3, "status": "LOW"},
  "heatPump": {"relayOn": true, "requestCount": 2},
  "boiler": {"setpoint": 90, "givenToBoiler": 55},
  "heatingProgress": 42
}`

const ruleStateJSON = `{
  "runningRulesMask": 51,
  "enabledRulesMask": 115,
  "ruleStates": [
    {"id": 1, "name": "MIN_TEMPERATURE", "state": "RUNNING"},
    {"id": 4, "name": "HOT_WATER_BOOST", "state": "COMPLETED"},
    {"id": 64, "name": "BOILER_CONTROL", "state": "RUNNING"}
  ]
}`

const minTempJSON = `{"trigger": 35, "target": 45}`
const highProdJSON = `{"maxTankTemp": 58, "minRunTime": 30, "confirmationTime": 5, "watchdogTimeout": 3, "pvThreshold": -700, "importLimit": 1000}`
const lowTempJSON = `{"trigger": 30, "target": 36}`
const displayJSON = `{"top": {"coldMedium": 35, "mediumHigh": 55}, "bottom": {"coldMedium": 25, "mediumHigh": 35}}`
const boilerJSON = `{"sensorTimeoutMin": 15, "efficiencyTimeoutMin": 30}`
const hotWaterBoostJSON = `{"target": 65}`
const systemJSON = `{"topSensorOffset": 5, "bottomSensorOffset": -3, "logLevel": 4}`

func TestGetStatus(t *testing.T) {
	client, _ := newTestClient(t, map[rs485.DeviceFunction]string{
		rs485.DeviceFunction_WATER_TANK_STATUS: statusJSON,
	})

	status, err := client.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if status.Top.Temperature != 21.3 || status.Top.Status != "LOW" {
		t.Errorf("top = %+v", status.Top)
	}
	if status.Bottom.Temperature != 21.3 || status.Bottom.Status != "LOW" {
		t.Errorf("bottom = %+v", status.Bottom)
	}
	if status.Boiler.Setpoint != 90 || status.Boiler.GivenToBoiler != 55 {
		t.Errorf("boiler = %+v", status.Boiler)
	}
	if !status.HeatPump.RelayOn || status.HeatPump.RequestCount != 2 {
		t.Errorf("heat pump = %+v", status.HeatPump)
	}
	if status.HeatingProgress != 42 {
		t.Errorf("heating progress = %d, want 42", status.HeatingProgress)
	}
}

func TestGetEnergy(t *testing.T) {
	client, _ := newTestClient(t, map[rs485.DeviceFunction]string{
		rs485.DeviceFunction_CURRENT_POWER: "1234",
	})

	watts, err := client.GetEnergy(context.Background())
	if err != nil {
		t.Fatalf("GetEnergy: %v", err)
	}
	if watts != 1234 {
		t.Errorf("watts = %d, want 1234", watts)
	}
}

func TestGetEnergyAcceptsFloatFormatting(t *testing.T) {
	client, _ := newTestClient(t, map[rs485.DeviceFunction]string{
		rs485.DeviceFunction_CURRENT_POWER: "1234.6",
	})

	watts, err := client.GetEnergy(context.Background())
	if err != nil {
		t.Fatalf("GetEnergy: %v", err)
	}
	if watts != 1235 {
		t.Errorf("watts = %d, want 1235", watts)
	}
}

func TestGetRules(t *testing.T) {
	client, _ := newTestClient(t, map[rs485.DeviceFunction]string{
		rs485.DeviceFunction_WATER_TANK_RULE_STATE: ruleStateJSON,
	})

	rules, err := client.GetRules(context.Background())
	if err != nil {
		t.Fatalf("GetRules: %v", err)
	}
	if len(rules) != 3 {
		t.Fatalf("len(rules) = %d, want 3", len(rules))
	}

	if rule := findRule(rules, 1); rule == nil || !rule.IsActive || !rule.IsEnabled || rule.State != models.RuleStateRunning {
		t.Errorf("rule 1 = %+v", rule)
	}
	if rule := findRule(rules, 4); rule == nil || rule.IsActive || rule.IsEnabled || rule.State != models.RuleStateCompleted {
		t.Errorf("rule 4 = %+v", rule)
	}
	if rule := findRule(rules, 64); rule == nil || rule.IsActive || !rule.IsEnabled || rule.Name != "BOILER_CONTROL" || rule.State != models.RuleStateRunning {
		t.Errorf("rule 64 = %+v", rule)
	}
}

func TestGetConfig(t *testing.T) {
	client, _ := newTestClient(t, map[rs485.DeviceFunction]string{
		rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG:        minTempJSON,
		rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG:       highProdJSON,
		rs485.DeviceFunction_WATER_TANK_HOT_WATER_BOOST_CFG: hotWaterBoostJSON,
		rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG:  lowTempJSON,
		rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG:         displayJSON,
		rs485.DeviceFunction_WATER_TANK_BOILER_CFG:          boilerJSON,
		rs485.DeviceFunction_WATER_TANK_SYSTEM_CFG:          systemJSON,
	})

	config, err := client.GetConfig(context.Background())
	if err != nil {
		t.Fatalf("GetConfig: %v", err)
	}
	if config.MinTemp.Trigger != 35 || config.MinTemp.Target != 45 {
		t.Errorf("minTemp = %+v", config.MinTemp)
	}
	if config.HighProd.PvThreshold != -700 || config.HighProd.ImportLimit != 1000 {
		t.Errorf("highProd = %+v", config.HighProd)
	}
	if config.Display.Top.MediumHigh != 55 || config.Display.Bottom.ColdMedium != 25 {
		t.Errorf("display = %+v", config.Display)
	}
	if config.Boiler.EfficiencyTimeoutMin != 30 {
		t.Errorf("boiler = %+v", config.Boiler)
	}
	if config.HotWaterBoost.Target != 65 {
		t.Errorf("hotWaterBoost = %+v", config.HotWaterBoost)
	}
	if config.System.TopSensorOffset != 5 || config.System.BottomSensorOffset != -3 || config.System.LogLevel != 4 {
		t.Errorf("system = %+v", config.System)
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

func TestSetRules(t *testing.T) {
	client, fake := newTestClient(t, nil)
	want := []string{"MIN_TEMPERATURE", "LEGIONELLA"}

	if err := client.SetRules(context.Background(), want); err != nil {
		t.Fatalf("SetRules: %v", err)
	}
	if got := fake.lastCommand.GetCommand(); got != rs485.DeviceCommand_UPDATE_WATER_TANK_RULES {
		t.Errorf("command = %v", got)
	}
	items := fake.lastCommand.GetItems()
	if items == nil {
		t.Fatal("items payload is nil")
	}
	got := items.GetItem()
	if len(got) != len(want) {
		t.Fatalf("items = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("items[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestTriggerRules(t *testing.T) {
	client, fake := newTestClient(t, nil)

	if err := client.TriggerRules(context.Background(), []string{"HOT_WATER_BOOST"}); err != nil {
		t.Fatalf("TriggerRules: %v", err)
	}
	if got := fake.lastCommand.GetCommand(); got != rs485.DeviceCommand_TRIGGER_WATER_TANK_RULES {
		t.Errorf("command = %v", got)
	}
	items := fake.lastCommand.GetItems()
	if items == nil || len(items.GetItem()) != 1 || items.GetItem()[0] != "HOT_WATER_BOOST" {
		t.Errorf("items = %v", items)
	}
}

func TestCancelRules(t *testing.T) {
	client, fake := newTestClient(t, nil)

	if err := client.CancelRules(context.Background(), []string{"LEGIONELLA"}); err != nil {
		t.Fatalf("CancelRules: %v", err)
	}
	if got := fake.lastCommand.GetCommand(); got != rs485.DeviceCommand_CANCEL_WATER_TANK_RULES {
		t.Errorf("command = %v", got)
	}
	items := fake.lastCommand.GetItems()
	if items == nil || len(items.GetItem()) != 1 || items.GetItem()[0] != "LEGIONELLA" {
		t.Errorf("items = %v", items)
	}
}

func TestWriteConfig(t *testing.T) {
	client, fake := newTestClient(t, nil)

	if err := client.WriteConfig(context.Background(), "target", 55); err != nil {
		t.Fatalf("WriteConfig: %v", err)
	}
	if got := fake.lastCommand.GetCommand(); got != rs485.DeviceCommand_WRITE_WATER_TANK_CFG {
		t.Errorf("command = %v", got)
	}
	write := fake.lastCommand.GetConfigWrite()
	if write == nil {
		t.Fatal("config write payload is nil")
	}
	if write.GetParamName() != "target" || write.GetValue() != 55 {
		t.Errorf("config write = %+v", write)
	}
}

func TestResetConfig(t *testing.T) {
	client, fake := newTestClient(t, nil)

	if err := client.ResetConfig(context.Background(), 65535); err != nil {
		t.Fatalf("ResetConfig: %v", err)
	}
	if got := fake.lastCommand.GetCommand(); got != rs485.DeviceCommand_RESET_WATER_TANK_CFG {
		t.Errorf("command = %v", got)
	}
	if got := fake.lastCommand.GetIntPayload(); got != 65535 {
		t.Errorf("mask = %d, want 65535", got)
	}
}

func TestNotifyEnergy(t *testing.T) {
	client, fake := newTestClient(t, nil)

	if err := client.NotifyEnergy(context.Background(), -700); err != nil {
		t.Fatalf("NotifyEnergy: %v", err)
	}
	if got := fake.lastCommand.GetCommand(); got != rs485.DeviceCommand_NOTIFY_WATER_TANK_WITH_ENERGY_BALANCE {
		t.Errorf("command = %v", got)
	}
	if got := fake.lastCommand.GetIntPayload(); got != -700 {
		t.Errorf("energy = %d, want -700", got)
	}
}

func TestWriteErrorPropagates(t *testing.T) {
	client, fake := newTestClient(t, nil)
	fake.failWrite = true

	err := client.SetRules(context.Background(), []string{"MIN_TEMPERATURE"})
	if !errors.Is(err, ErrWriteRejected) {
		t.Fatalf("error = %v, want ErrWriteRejected", err)
	}
	if fake.writeCalls != 1 {
		t.Errorf("write calls = %d, want 1", fake.writeCalls)
	}
}

func TestWriteRetriesUnavailable(t *testing.T) {
	retry := config.RetryConfig{
		MaxAttempts:    3,
		InitialBackoff: time.Millisecond,
		MaxBackoff:     5 * time.Millisecond,
		Multiplier:     2,
	}
	client, fake := newTestClientWithOptions(t, nil, WithWriteRetry(retry))
	fake.writeFailures = 2

	if err := client.SetRules(context.Background(), []string{"MIN_TEMPERATURE"}); err != nil {
		t.Fatalf("SetRules: %v", err)
	}
	if fake.writeCalls != 3 {
		t.Errorf("write calls = %d, want 3", fake.writeCalls)
	}
}

func TestWriteStopsAfterMaxAttempts(t *testing.T) {
	retry := config.RetryConfig{
		MaxAttempts:    2,
		InitialBackoff: time.Millisecond,
		MaxBackoff:     5 * time.Millisecond,
		Multiplier:     2,
	}
	client, fake := newTestClientWithOptions(t, nil, WithWriteRetry(retry))
	fake.writeFailures = 10

	err := client.SetRules(context.Background(), []string{"MIN_TEMPERATURE"})
	if !errors.Is(err, ErrWriteUnavailable) {
		t.Fatalf("error = %v, want ErrWriteUnavailable", err)
	}
	if fake.writeCalls != 2 {
		t.Errorf("write calls = %d, want 2", fake.writeCalls)
	}
}

func TestNextWriteBackoff(t *testing.T) {
	retry := config.RetryConfig{InitialBackoff: time.Second, MaxBackoff: 3 * time.Second, Multiplier: 2}
	if got := nextWriteBackoff(retry.InitialBackoff, retry); got != 2*time.Second {
		t.Errorf("next = %v, want 2s", got)
	}
	if got := nextWriteBackoff(2*time.Second, retry); got != 3*time.Second {
		t.Errorf("next = %v, want 3s", got)
	}
	if got := nextWriteBackoff(3*time.Second, retry); got != 3*time.Second {
		t.Errorf("next = %v, want 3s", got)
	}
}
