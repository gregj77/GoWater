package main

import (
	"context"

	"github.com/gregj77/GoWater/internal/api"
	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/firmware"
	grpcclient "github.com/gregj77/GoWater/internal/grpc"
	"github.com/gregj77/GoWater/internal/metrics"
	"github.com/gregj77/GoWater/internal/scheduler"
	"github.com/gregj77/GoWater/internal/service"
	"github.com/gregj77/GoWater/internal/version"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	rs485 "github.com/gregj77/gRPCModbusAdapter/grpc2modbus-sdk-go"
)

func main() {
	startedAt := time.Now()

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
	slog.Info("Starting service...", "version", version.Version, "commit", version.Commit)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		return
	}

	conn, err := grpc.NewClient(cfg.GRPC.Address(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)

	if err != nil {
		slog.Error("no grpc service connection....", "error", err)
		return
	}
	defer conn.Close()

	client := rs485.NewModbusDeviceServiceClient(conn)
	rdr := service.NewStatusReaderWithRetry(client, cfg.Intervals, cfg.GRPC.ReadRetry)
	rdr.ObserveStatusStreamAsync(ctx)

	tankService := service.NewTankService(rdr)

	tankClient := grpcclient.New(client,
		grpcclient.WithWriteRetry(cfg.GRPC.WriteRetry),
		grpcclient.WithRequestTimeout(cfg.GRPC.RequestTimeout),
	)
	commander := service.NewTankCommander(tankClient, tankService)

	controller := service.NewWaterTankController(client, rdr.PowerBalance, cfg.Intervals.Energy)
	controller.Init(ctx)

	scheduleStore := scheduler.NewStore(cfg.Scheduler.Dir)
	scheduleRunner := scheduler.New(scheduleStore, scheduler.NewExecutor(commander), cfg.Scheduler.Tick)
	go scheduleRunner.Run(ctx)

	metrics.Register()
	firmwareStore := firmware.NewStore(cfg.OTA.Dir)
	router := api.NewRouter(tankService, commander, cfg.Intervals, startedAt,
		api.WithSchedules(scheduleStore), api.WithFirmware(firmwareStore))

	if cfg.OTA.Enabled {
		agentRouter := api.NewAgentRouter(firmwareStore, api.AgentConfig{
			Token:        cfg.OTA.AgentToken,
			AdvertiseURL: cfg.OTA.AdvertiseURL,
		})
		agentAddress := ":" + strconv.Itoa(cfg.OTA.AgentPort)
		go func() {
			slog.Info("agent (OTA) server listening", "address", agentAddress, "advertiseURL", cfg.OTA.AdvertiseURL)
			if err := http.ListenAndServe(agentAddress, agentRouter); err != nil {
				log.Fatal(err)
			}
		}()
	}

	go func() {
		slog.Info("metrics server listening", "address", cfg.Metrics.Address())
		if err := http.ListenAndServe(cfg.Metrics.Address(), promhttp.Handler()); err != nil {
			log.Fatal(err)
		}
	}()

	go func() {
		slog.Info("HTTP server listening", "address", cfg.HTTP.Address())
		if err := http.ListenAndServe(cfg.HTTP.Address(), router); err != nil {
			log.Fatal(err)
		}
	}()

	// Graceful shutdown
	<-ctx.Done()
	slog.Info("closing...")
}
