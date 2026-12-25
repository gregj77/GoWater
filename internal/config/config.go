// Package config provides the strongly typed GoWater configuration loaded
// from environment variables. Loading fails fast on invalid values.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type GoWaterConfig struct {
	GRPC      GRPCConfig
	HTTP      HTTPConfig
	Metrics   ListenConfig
	Intervals ReadIntervals
	Scheduler SchedulerConfig
	OTA       OTAConfig
}

// OTAConfig configures the device agent API: a dedicated listener the ESP32 uses
// to check for and download firmware. It is deliberately separate from the user
// API, so the full control surface never has to be exposed to the device
// network.
type OTAConfig struct {
	Enabled      bool
	AgentPort    int
	AgentToken   string
	Dir          string
	AdvertiseURL string
}

// SchedulerConfig points the rule scheduler at the directory holding one JSON
// file per schedule (bind it to a persistent volume) and sets how often the
// scheduler evaluates due triggers.
type SchedulerConfig struct {
	Dir  string
	Tick time.Duration
}

type ReadIntervals struct {
	Status time.Duration
	Energy time.Duration
	Rules  time.Duration
	Config time.Duration
}

type GRPCConfig struct {
	Host           string
	Port           int
	RequestTimeout time.Duration
	ReadRetry      RetryConfig
	WriteRetry     RetryConfig
}

func (c GRPCConfig) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

type ListenConfig struct {
	Host string
	Port int
}

func (c ListenConfig) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

type HTTPConfig struct {
	ListenConfig
	ReadHeaderTimeout time.Duration
	ShutdownTimeout   time.Duration
}

type RetryConfig struct {
	// MaxAttempts <= 0 means infinite retries.
	MaxAttempts    int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	Multiplier     float64
}

func Load() (GoWaterConfig, error) {
	l := &loader{}

	cfg := GoWaterConfig{
		GRPC: GRPCConfig{
			Host:           l.string("GOWATER_GRPC_HOST", "localhost"),
			Port:           l.integer("GOWATER_GRPC_PORT", 9090),
			RequestTimeout: l.duration("GOWATER_GRPC_TIMEOUT", 30*time.Second),
			ReadRetry: RetryConfig{
				MaxAttempts:    l.integer("GOWATER_GRPC_READ_RETRY_MAX_ATTEMPTS", 0),
				InitialBackoff: l.duration("GOWATER_GRPC_READ_RETRY_INITIAL", time.Second),
				MaxBackoff:     l.duration("GOWATER_GRPC_READ_RETRY_MAX", 30*time.Second),
				Multiplier:     l.float("GOWATER_GRPC_READ_RETRY_MULTIPLIER", 2.0),
			},
			WriteRetry: RetryConfig{
				MaxAttempts:    l.integer("GOWATER_GRPC_WRITE_RETRY_MAX_ATTEMPTS", 4),
				InitialBackoff: l.duration("GOWATER_GRPC_WRITE_RETRY_INITIAL", time.Second),
				MaxBackoff:     l.duration("GOWATER_GRPC_WRITE_RETRY_MAX", 10*time.Second),
				Multiplier:     l.float("GOWATER_GRPC_WRITE_RETRY_MULTIPLIER", 2.0),
			},
		},
		HTTP: HTTPConfig{
			ListenConfig: ListenConfig{
				Host: l.string("GOWATER_HTTP_HOST", ""),
				Port: l.integer("GOWATER_HTTP_PORT", 8088),
			},
			ReadHeaderTimeout: l.duration("GOWATER_HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
			ShutdownTimeout:   l.duration("GOWATER_HTTP_SHUTDOWN_TIMEOUT", 10*time.Second),
		},
		Metrics: ListenConfig{
			Host: l.string("GOWATER_METRICS_HOST", ""),
			Port: l.integer("GOWATER_METRICS_PORT", 9091),
		},
		Intervals: ReadIntervals{
			Status: l.duration("GOWATER_STATUS_READ_INTERVAL", 60*time.Second),
			Energy: l.duration("GOWATER_ENERGY_READ_INTERVAL", 45*time.Second),
			Rules:  l.duration("GOWATER_RULES_READ_INTERVAL", 600*time.Second),
			Config: l.duration("GOWATER_CONFIG_READ_INTERVAL", 600*time.Second),
		},
		Scheduler: SchedulerConfig{
			Dir:  l.string("GOWATER_SCHEDULES_DIR", "schedules"),
			Tick: l.duration("GOWATER_SCHEDULER_TICK", 30*time.Second),
		},
		OTA: OTAConfig{
			Enabled:      l.boolean("GOWATER_OTA_ENABLED", false),
			AgentPort:    l.integer("GOWATER_OTA_AGENT_PORT", 8089),
			AgentToken:   l.string("GOWATER_OTA_AGENT_TOKEN", ""),
			Dir:          l.string("GOWATER_OTA_DIR", "firmware"),
			AdvertiseURL: strings.TrimRight(l.string("GOWATER_OTA_ADVERTISE_URL", ""), "/"),
		},
	}

	if l.err != nil {
		return GoWaterConfig{}, l.err
	}
	if err := cfg.Validate(); err != nil {
		return GoWaterConfig{}, err
	}
	return cfg, nil
}

func (c GoWaterConfig) Validate() error {
	if err := validateListen("grpc", c.GRPC.Host, c.GRPC.Port); err != nil {
		return err
	}
	if err := validateListen("http", c.HTTP.Host, c.HTTP.Port); err != nil {
		return err
	}
	if err := validateListen("metrics", c.Metrics.Host, c.Metrics.Port); err != nil {
		return err
	}
	if c.GRPC.RequestTimeout <= 0 {
		return fmt.Errorf("GOWATER_GRPC_TIMEOUT must be positive")
	}
	if err := validateRetry("read", c.GRPC.ReadRetry, true); err != nil {
		return err
	}
	if err := validateRetry("write", c.GRPC.WriteRetry, false); err != nil {
		return err
	}
	if c.HTTP.ReadHeaderTimeout <= 0 {
		return fmt.Errorf("GOWATER_HTTP_READ_HEADER_TIMEOUT must be positive")
	}
	if c.HTTP.ShutdownTimeout <= 0 {
		return fmt.Errorf("GOWATER_HTTP_SHUTDOWN_TIMEOUT must be positive")
	}
	if c.Intervals.Status <= 0 {
		return fmt.Errorf("GOWATER_STATUS_READ_INTERVAL must be positive")
	}
	if c.Intervals.Energy <= 0 {
		return fmt.Errorf("GOWATER_ENERGY_READ_INTERVAL must be positive")
	}
	if c.Intervals.Rules <= 0 {
		return fmt.Errorf("GOWATER_RULES_READ_INTERVAL must be positive")
	}
	if c.Intervals.Config <= 0 {
		return fmt.Errorf("GOWATER_CONFIG_READ_INTERVAL must be positive")
	}
	if strings.TrimSpace(c.Scheduler.Dir) == "" {
		return fmt.Errorf("GOWATER_SCHEDULES_DIR must not be blank")
	}
	if c.Scheduler.Tick <= 0 {
		return fmt.Errorf("GOWATER_SCHEDULER_TICK must be positive")
	}
	if c.OTA.Enabled {
		if err := validateListen("ota agent", "", c.OTA.AgentPort); err != nil {
			return err
		}
		if strings.TrimSpace(c.OTA.AgentToken) == "" {
			return fmt.Errorf("GOWATER_OTA_AGENT_TOKEN must be set when OTA is enabled")
		}
		if strings.TrimSpace(c.OTA.Dir) == "" {
			return fmt.Errorf("GOWATER_OTA_DIR must not be blank")
		}
		advertise, err := url.Parse(c.OTA.AdvertiseURL)
		if err != nil || advertise.Scheme == "" || advertise.Host == "" {
			return fmt.Errorf("GOWATER_OTA_ADVERTISE_URL must be an absolute URL, e.g. http://192.168.2.2:12189")
		}
	}
	return nil
}

func validateListen(name, host string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("%s port must be in range 1-65535, got %d", name, port)
	}
	return nil
}

func validateRetry(name string, retry RetryConfig, allowInfinite bool) error {
	if retry.MaxAttempts < 0 || (!allowInfinite && retry.MaxAttempts == 0) {
		if allowInfinite {
			return fmt.Errorf("%s retry max attempts must be >= 0", name)
		}
		return fmt.Errorf("%s retry max attempts must be >= 1", name)
	}
	if retry.InitialBackoff <= 0 {
		return fmt.Errorf("%s retry initial backoff must be positive", name)
	}
	if retry.MaxBackoff < retry.InitialBackoff {
		return fmt.Errorf("%s retry max backoff must be >= initial backoff", name)
	}
	if retry.Multiplier < 1 {
		return fmt.Errorf("%s retry multiplier must be >= 1", name)
	}
	return nil
}

type loader struct {
	err error
}

func (l *loader) string(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func (l *loader) integer(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		l.record(key, err)
		return fallback
	}
	return parsed
}

func (l *loader) duration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		l.record(key, err)
		return fallback
	}
	return parsed
}

func (l *loader) boolean(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		l.record(key, err)
		return fallback
	}
	return parsed
}

func (l *loader) float(key string, fallback float64) float64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		l.record(key, err)
		return fallback
	}
	return parsed
}

func (l *loader) record(key string, err error) {
	if l.err == nil {
		l.err = fmt.Errorf("%s: %w", key, err)
	}
}
