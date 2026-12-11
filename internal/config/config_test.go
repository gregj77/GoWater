package config

import (
	"testing"
	"time"
)

func clearEnv(t *testing.T) {
	keys := []string{
		"GOWATER_GRPC_HOST", "GOWATER_GRPC_PORT", "GOWATER_GRPC_TIMEOUT",
		"GOWATER_GRPC_READ_RETRY_MAX_ATTEMPTS", "GOWATER_GRPC_READ_RETRY_INITIAL",
		"GOWATER_GRPC_READ_RETRY_MAX", "GOWATER_GRPC_READ_RETRY_MULTIPLIER",
		"GOWATER_GRPC_WRITE_RETRY_MAX_ATTEMPTS", "GOWATER_GRPC_WRITE_RETRY_INITIAL",
		"GOWATER_GRPC_WRITE_RETRY_MAX", "GOWATER_GRPC_WRITE_RETRY_MULTIPLIER",
		"GOWATER_HTTP_HOST", "GOWATER_HTTP_PORT",
		"GOWATER_HTTP_READ_HEADER_TIMEOUT", "GOWATER_HTTP_SHUTDOWN_TIMEOUT",
		"GOWATER_METRICS_HOST", "GOWATER_METRICS_PORT",
		"GOWATER_STATUS_READ_INTERVAL", "GOWATER_ENERGY_READ_INTERVAL",
		"GOWATER_RULES_READ_INTERVAL", "GOWATER_CONFIG_READ_INTERVAL",
		"GOWATER_SCHEDULES_DIR", "GOWATER_SCHEDULER_TICK",
	}
	for _, key := range keys {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got := cfg.GRPC.Address(); got != "localhost:9090" {
		t.Errorf("grpc address = %q, want localhost:9090", got)
	}
	if got := cfg.HTTP.Address(); got != ":8088" {
		t.Errorf("http address = %q, want :8088", got)
	}
	if got := cfg.Metrics.Address(); got != ":9091" {
		t.Errorf("metrics address = %q, want :9091", got)
	}
	if cfg.GRPC.RequestTimeout != 30*time.Second {
		t.Errorf("timeout = %v, want 30s", cfg.GRPC.RequestTimeout)
	}
	if cfg.GRPC.ReadRetry.MaxAttempts != 0 {
		t.Errorf("read retry max attempts = %d, want 0 (infinite)", cfg.GRPC.ReadRetry.MaxAttempts)
	}
	if cfg.GRPC.WriteRetry.MaxAttempts != 4 {
		t.Errorf("write retry max attempts = %d, want 4", cfg.GRPC.WriteRetry.MaxAttempts)
	}
	if cfg.Intervals.Status != 60*time.Second {
		t.Errorf("status read interval = %v, want 60s", cfg.Intervals.Status)
	}
	if cfg.Intervals.Energy != 45*time.Second {
		t.Errorf("energy read interval = %v, want 45s", cfg.Intervals.Energy)
	}
	if cfg.Intervals.Rules != 600*time.Second {
		t.Errorf("rules read interval = %v, want 600s", cfg.Intervals.Rules)
	}
	if cfg.Intervals.Config != 600*time.Second {
		t.Errorf("config read interval = %v, want 600s", cfg.Intervals.Config)
	}
	if cfg.Scheduler.Dir != "schedules" {
		t.Errorf("schedules dir = %q, want schedules", cfg.Scheduler.Dir)
	}
	if cfg.Scheduler.Tick != 30*time.Second {
		t.Errorf("scheduler tick = %v, want 30s", cfg.Scheduler.Tick)
	}
}

func TestLoadOverrides(t *testing.T) {
	clearEnv(t)

	t.Setenv("GOWATER_GRPC_HOST", "adapter")
	t.Setenv("GOWATER_GRPC_PORT", "7070")
	t.Setenv("GOWATER_GRPC_TIMEOUT", "5s")
	t.Setenv("GOWATER_GRPC_READ_RETRY_INITIAL", "2s")
	t.Setenv("GOWATER_GRPC_READ_RETRY_MAX", "30s")
	t.Setenv("GOWATER_GRPC_READ_RETRY_MULTIPLIER", "1.5")
	t.Setenv("GOWATER_GRPC_WRITE_RETRY_MAX_ATTEMPTS", "7")
	t.Setenv("GOWATER_HTTP_HOST", "127.0.0.1")
	t.Setenv("GOWATER_HTTP_PORT", "8090")
	t.Setenv("GOWATER_METRICS_HOST", "127.0.0.1")
	t.Setenv("GOWATER_METRICS_PORT", "9092")
	t.Setenv("GOWATER_STATUS_READ_INTERVAL", "7s")
	t.Setenv("GOWATER_ENERGY_READ_INTERVAL", "9s")
	t.Setenv("GOWATER_RULES_READ_INTERVAL", "11s")
	t.Setenv("GOWATER_CONFIG_READ_INTERVAL", "13s")
	t.Setenv("GOWATER_SCHEDULES_DIR", "/data/schedules")
	t.Setenv("GOWATER_SCHEDULER_TICK", "15s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got := cfg.GRPC.Address(); got != "adapter:7070" {
		t.Errorf("grpc address = %q, want adapter:7070", got)
	}
	if got := cfg.HTTP.Address(); got != "127.0.0.1:8090" {
		t.Errorf("http address = %q, want 127.0.0.1:8090", got)
	}
	if cfg.GRPC.RequestTimeout != 5*time.Second {
		t.Errorf("timeout = %v, want 5s", cfg.GRPC.RequestTimeout)
	}
	if cfg.GRPC.ReadRetry.InitialBackoff != 2*time.Second {
		t.Errorf("read retry initial = %v, want 2s", cfg.GRPC.ReadRetry.InitialBackoff)
	}
	if cfg.GRPC.ReadRetry.Multiplier != 1.5 {
		t.Errorf("read retry multiplier = %v, want 1.5", cfg.GRPC.ReadRetry.Multiplier)
	}
	if cfg.GRPC.WriteRetry.MaxAttempts != 7 {
		t.Errorf("write retry max attempts = %d, want 7", cfg.GRPC.WriteRetry.MaxAttempts)
	}
	if cfg.Intervals.Status != 7*time.Second {
		t.Errorf("status read interval = %v, want 7s", cfg.Intervals.Status)
	}
	if cfg.Intervals.Energy != 9*time.Second {
		t.Errorf("energy read interval = %v, want 9s", cfg.Intervals.Energy)
	}
	if cfg.Intervals.Rules != 11*time.Second {
		t.Errorf("rules read interval = %v, want 11s", cfg.Intervals.Rules)
	}
	if cfg.Intervals.Config != 13*time.Second {
		t.Errorf("config read interval = %v, want 13s", cfg.Intervals.Config)
	}
	if cfg.Scheduler.Dir != "/data/schedules" {
		t.Errorf("schedules dir = %q, want /data/schedules", cfg.Scheduler.Dir)
	}
	if cfg.Scheduler.Tick != 15*time.Second {
		t.Errorf("scheduler tick = %v, want 15s", cfg.Scheduler.Tick)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	clearEnv(t)
	t.Setenv("GOWATER_GRPC_PORT", "70000")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid port")
	}
}

func TestLoadInvalidHTTPPort(t *testing.T) {
	clearEnv(t)
	t.Setenv("GOWATER_HTTP_PORT", "70000")

	if _, err := Load(); err == nil {
		t.Fatalf("expected error for invalid http port")
	}
}

func TestLoadInvalidMetricsPort(t *testing.T) {
	clearEnv(t)
	t.Setenv("GOWATER_METRICS_PORT", "70000")

	if _, err := Load(); err == nil {
		t.Fatalf("expected error for invalid metrics port")
	}
}

func TestLoadInvalidInterval(t *testing.T) {
	clearEnv(t)
	t.Setenv("GOWATER_STATUS_READ_INTERVAL", "-1s")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid read interval")
	}
}

func TestLoadInvalidDuration(t *testing.T) {
	clearEnv(t)
	t.Setenv("GOWATER_GRPC_TIMEOUT", "not-a-duration")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for invalid duration")
	}
}
