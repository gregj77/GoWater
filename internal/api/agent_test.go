package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gregj77/GoWater/internal/firmware"
)

const agentToken = "s3cret-token"

func seededStore(t *testing.T, version string, payload []byte) FirmwareStore {
	t.Helper()
	store := firmware.NewStore(t.TempDir())
	if version != "" {
		if _, err := store.Save(version, "notes", bytes.NewReader(payload)); err != nil {
			t.Fatalf("seed store: %v", err)
		}
	}
	return store
}

func newAgent(store FirmwareStore) http.Handler {
	return NewAgentRouter(store, AgentConfig{Token: agentToken, AdvertiseURL: "http://192.168.2.2:12189"})
}

func doAgent(router http.Handler, method, target, token string, body io.Reader) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, body)
	if token != "" {
		request.Header.Set(AgentTokenHeader, token)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestAgentRequiresToken(t *testing.T) {
	router := newAgent(seededStore(t, "1.2.3", apiImage(32)))

	for _, token := range []string{"", "wrong"} {
		recorder := doAgent(router, http.MethodGet, "/agent/v1/update", token, nil)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("token %q status = %d, want 401", token, recorder.Code)
		}
		if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
			t.Errorf("content type = %q, want application/problem+json", got)
		}
	}
}

func TestAgentUpdateNoFirmware(t *testing.T) {
	router := newAgent(seededStore(t, "", nil))
	recorder := doAgent(router, http.MethodGet, "/agent/v1/update?current=1.0.0", agentToken, nil)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204 (body %s)", recorder.Code, recorder.Body)
	}
}

func TestAgentUpdateUpToDate(t *testing.T) {
	router := newAgent(seededStore(t, "1.2.3", apiImage(32)))
	for _, current := range []string{"1.2.3", "2.0.0"} {
		recorder := doAgent(router, http.MethodGet, "/agent/v1/update?current="+current, agentToken, nil)
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("current %q status = %d, want 204", current, recorder.Code)
		}
	}
}

func TestAgentUpdateAvailable(t *testing.T) {
	router := newAgent(seededStore(t, "1.2.3", apiImage(64)))
	recorder := doAgent(router, http.MethodGet, "/agent/v1/update?current=1.0.0", agentToken, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body)
	}

	var response agentUpdateResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.Version != "1.2.3" || response.Size != 64 || response.SHA256 == "" {
		t.Errorf("response = %+v", response)
	}
	want := "http://192.168.2.2:12189/agent/v1/firmware/1.2.3"
	if response.URL != want {
		t.Errorf("url = %q, want %q", response.URL, want)
	}
}

func TestAgentFirmwareDownload(t *testing.T) {
	payload := apiImage(300)
	router := newAgent(seededStore(t, "1.2.3", payload))

	recorder := doAgent(router, http.MethodGet, "/agent/v1/firmware/1.2.3", agentToken, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if !bytes.Equal(recorder.Body.Bytes(), payload) {
		t.Errorf("payload mismatch: got %d bytes", recorder.Body.Len())
	}
	if got := recorder.Header().Get("X-Firmware-Version"); got != "1.2.3" {
		t.Errorf("X-Firmware-Version = %q, want 1.2.3", got)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q, want application/octet-stream", got)
	}
}

func TestAgentFirmwareNotFound(t *testing.T) {
	router := newAgent(seededStore(t, "1.2.3", apiImage(16)))
	recorder := doAgent(router, http.MethodGet, "/agent/v1/firmware/9.9.9", agentToken, nil)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestAgentReportPersistsDeviceState(t *testing.T) {
	store := firmware.NewStore(t.TempDir())
	router := newAgent(store)

	recorder := doAgent(router, http.MethodPost, "/agent/v1/report", agentToken,
		strings.NewReader(`{"version":"1.3.0","status":"booted"}`))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("report status = %d, want 204 (body %s)", recorder.Code, recorder.Body)
	}

	state, ok, err := store.DeviceState()
	if err != nil || !ok {
		t.Fatalf("DeviceState = (%v, %v), want ok", ok, err)
	}
	if state.Version != "1.3.0" || state.Status != "booted" {
		t.Errorf("state = %+v", state)
	}
	if state.ReportedAt.IsZero() {
		t.Error("reportedAt is zero")
	}
}

func TestAgentReport(t *testing.T) {
	router := newAgent(seededStore(t, "1.2.3", apiImage(16)))

	recorder := doAgent(router, http.MethodPost, "/agent/v1/report", agentToken,
		strings.NewReader(`{"version":"1.2.3","status":"booted"}`))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("report status = %d, want 204 (body %s)", recorder.Code, recorder.Body)
	}

	recorder = doAgent(router, http.MethodPost, "/agent/v1/report", agentToken,
		strings.NewReader(`{"status":"booted"}`))
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing version status = %d, want 422", recorder.Code)
	}
}
