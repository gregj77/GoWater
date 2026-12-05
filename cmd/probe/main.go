// Probe diagnostyczny Fazy R.
//
// Plik tymczasowy (do usunięcia po ustaleniu formatów odpowiedzi
// WATER_TANK_ACTIVE_RULES / WATER_TANK_ENABLED_RULES / grup 14-18).
// Subskrybuje wszystkie funkcje odczytu z readIntervalInSeconds=0 i drukuje
// surowe Response (functionName, dataType, unit, value).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func main() {
	addr := flag.String("addr", "localhost:9090", "adres adaptera gRPC")
	device := flag.String("device", "WaterTank", "nazwa urządzenia")
	timeout := flag.Duration("timeout", 45*time.Second, "czas trwania probe")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe: cannot create client: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()

	client := rs485.NewModbusDeviceServiceClient(conn)
	query := &rs485.Query{Request: []*rs485.DeviceRequest{
		{
			DeviceName:   *device,
			ReadRequests: requestedReads(),
		},
		{
			DeviceName: "MainMeter",
			ReadRequests: []*rs485.Request{{
				FunctionName:          rs485.DeviceFunction_CURRENT_POWER,
				ReadIntervalInSeconds: 0,
			}},
		},
	}}

	stream, err := client.SubscribeForDeviceData(ctx, query)
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe: subscribe error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("probe: subscribed addr=%s device=%s timeout=%s\n", *addr, *device, *timeout)

	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			fmt.Println("probe: EOF")
			return
		}
		if ctx.Err() != nil {
			fmt.Println("probe: PROBE DONE (timeout)")
			return
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "probe: recv error: %v\n", err)
			return
		}
		dump(resp)
	}
}

func requestedReads() []*rs485.Request {
	functions := []rs485.DeviceFunction{
		rs485.DeviceFunction_WATER_TANK_COMBINED_STATUS,
		rs485.DeviceFunction_WATER_TANK_ACTIVE_RULES,
		rs485.DeviceFunction_WATER_TANK_ENABLED_RULES,
		rs485.DeviceFunction_WATER_TANK_MIN_TEMP_CFG,
		rs485.DeviceFunction_WATER_TANK_HIGH_PROD_CFG,
		rs485.DeviceFunction_WATER_TANK_LOW_TEMP_BOOST_CFG,
		rs485.DeviceFunction_WATER_TANK_DISPLAY_CFG,
		rs485.DeviceFunction_WATER_TANK_BOILER_CFG,
	}
	reads := make([]*rs485.Request, 0, len(functions))
	for _, fn := range functions {
		reads = append(reads, &rs485.Request{
			FunctionName:          fn,
			ReadIntervalInSeconds: 0,
		})
	}
	return reads
}

func dump(resp *rs485.Response) {
	value := resp.GetValue()
	pretty := value
	if json.Valid([]byte(value)) {
		var buf bytes.Buffer
		if json.Indent(&buf, []byte(value), "", "  ") == nil {
			pretty = buf.String()
		}
	}

	fmt.Printf("--- functionName=%s dataType=%q unit=%q device=%q value=\n%s\n",
		resp.GetFunctionName().String(),
		resp.GetDataType(),
		resp.GetUnit(),
		resp.GetDeviceName(),
		pretty,
	)
}
