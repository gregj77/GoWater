package config

import "testing"

func TestLoadRejectsZeroWriteAttempts(t *testing.T) {
	clearEnv(t)
	t.Setenv("GOWATER_GRPC_WRITE_RETRY_MAX_ATTEMPTS", "0")

	if _, err := Load(); err == nil {
		t.Fatal("expected error for zero write retry attempts")
	}
}
