package main

import (
	"context"
	"fmt"
	"github.com/gregj77/GoWater/internal/service"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
)

const RetryPolicy = `{
    "methodConfig": [{
        "name": [{"service": "rs485.ModbusDeviceService"}],
        "waitForReady": true,
        "retryPolicy": {
            "MaxAttempts": 4,
            "InitialBackoff": "1s",
            "MaxBackoff": "10s",
            "BackoffMultiplier": 2.0,
            "RetryableStatusCodes": ["UNAVAILABLE"]
        }
    }]
}`

func main() {

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	slogOpts := &slog.HandlerOptions{
		Level: slog.LevelDebug,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if d, ok := a.Value.Any().(time.Duration); ok {
				return slog.String(a.Key, d.String())
			}
			return a
		},
	}

	handler := slog.NewJSONHandler(os.Stdout, slogOpts)

	logger := slog.New(handler)
	slog.SetDefault(logger)

	// Logowanie na konsolę (zgodnie z wymogiem Docker logs)
	slog.Info("Uruchamianie serwisu...")

	// Endpoint dla metryk i healthchecka
	http.Handle("/metrics", promhttp.Handler())
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "OK")
	})

	conn, err := grpc.NewClient("localhost:9090",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultServiceConfig(RetryPolicy),
	)

	if err != nil {
		slog.Error("no grpc service connection....", "error", err)
		return
	}
	defer conn.Close()

	client := rs485.NewModbusDeviceServiceClient(conn)
	rdr := service.NewStatusReader(client)
	rdr.ObserveStatusStreamAsync(ctx)

	controller := service.NewWaterTankController(client, rdr.PowerBalance)
	controller.Init(ctx)

	go func() {
		slog.Info("Serwer HTTP (Metrics/Health) na porcie :8080")
		if err := http.ListenAndServe(":8088", nil); err != nil {
			log.Fatal(err)
		}
	}()

	// Graceful shutdown
	<-ctx.Done()
	slog.Info("Zamykanie aplikacji...")
}
