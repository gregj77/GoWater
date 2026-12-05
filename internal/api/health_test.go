package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/version"
)

func TestHealthHandler(t *testing.T) {
	oldVersion, oldCommit, oldBuildTime := version.Version, version.Commit, version.BuildTime
	version.Version = "v0.1.42"
	version.Commit = "abc1234"
	version.BuildTime = "2026-12-05T12:00:00Z"
	t.Cleanup(func() {
		version.Version = oldVersion
		version.Commit = oldCommit
		version.BuildTime = oldBuildTime
	})

	startedAt := time.Now().Add(-90 * time.Second)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)

	HealthHandler(startedAt)(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("content type = %q, want application/json", got)
	}

	var response HealthResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Status != "ok" {
		t.Errorf("status = %q, want ok", response.Status)
	}
	if response.Version != "v0.1.42" || response.Commit != "abc1234" {
		t.Errorf("version info = %+v", response.Info)
	}
	if response.GoVersion == "" {
		t.Error("goVersion is empty")
	}
	if response.UptimeSeconds < 89 {
		t.Errorf("uptime = %d, want >= 89", response.UptimeSeconds)
	}
}
