package api

import (
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/gregj77/GoWater/internal/firmware"
)

// AgentTokenHeader is the header the ESP32 must send on every agent request.
const AgentTokenHeader = "X-Agent-Token"

// AgentConfig configures the device-facing API.
type AgentConfig struct {
	Token        string // required; an empty token rejects every request
	AdvertiseURL string // base URL handed to the device, e.g. http://192.168.2.2:12189
}

// NewAgentRouter builds the minimal, token-protected router the ESP32 uses for
// over-the-air updates. It is served on its own listener, separate from the user
// API, so the full control surface never reaches the device network.
func NewAgentRouter(store FirmwareStore, config AgentConfig) http.Handler {
	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Use(chimiddleware.RealIP)
	router.Use(RequestLogger)
	router.Use(Recovery)
	router.Use(agentAuth(config.Token))

	router.Get("/agent/v1/update", agentUpdate(store, strings.TrimRight(config.AdvertiseURL, "/")))
	router.Get("/agent/v1/firmware/{version}", agentFirmware(store))
	router.Post("/agent/v1/report", agentReport(store))

	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, http.StatusNotFound, "Not found", "No agent route matches the request.")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, http.StatusMethodNotAllowed, "Method not allowed", "The agent route does not support this HTTP method.")
	})
	return router
}

// agentAuth rejects any request that does not carry the shared token. The
// comparison is constant time so the token cannot be guessed byte by byte.
func agentAuth(token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			provided := r.Header.Get(AgentTokenHeader)
			if token == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
				slog.Warn("agent request rejected", "remote", r.RemoteAddr, "path", r.URL.Path)
				writeProblem(w, http.StatusUnauthorized, "Unauthorized", "A valid "+AgentTokenHeader+" is required.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type agentUpdateResponse struct {
	Version string `json:"version"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	URL     string `json:"url"`
	Notes   string `json:"notes,omitempty"`
}

// agentUpdate tells the device whether a newer image is published. Up to date
// (or nothing published) is 204 No Content; otherwise 200 with the download URL.
// The device passes its own version as ?current=<version>.
func agentUpdate(store FirmwareStore, advertiseURL string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		latest, ok, err := store.Latest()
		if err != nil {
			slog.Error("agent update check failed", "error", err)
			writeProblem(w, http.StatusInternalServerError, "Firmware lookup failed", "The published firmware could not be read.")
			return
		}

		current := strings.TrimSpace(r.URL.Query().Get("current"))
		if !ok || (current != "" && firmware.Compare(current, latest.Version) >= 0) {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
			return
		}

		writeJSON(w, http.StatusOK, agentUpdateResponse{
			Version: latest.Version,
			Size:    latest.Size,
			SHA256:  latest.SHA256,
			URL:     advertiseURL + "/agent/v1/firmware/" + latest.Version,
			Notes:   latest.Notes,
		})
	}
}

// agentFirmware streams the payload for one published version.
func agentFirmware(store FirmwareStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		version := chi.URLParam(r, "version")
		image, path, err := store.Get(version)
		if err != nil {
			if errors.Is(err, firmware.ErrNotFound) {
				writeProblem(w, http.StatusNotFound, "Firmware image not found", "No published image matches the requested version.")
				return
			}
			slog.Error("agent firmware lookup failed", "error", err, "version", version)
			writeProblem(w, http.StatusInternalServerError, "Firmware lookup failed", "The published firmware could not be read.")
			return
		}

		servePayload(w, r, image, path, "")
	}
}

type agentReportRequest struct {
	Version string `json:"version"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// agentReport records what the device says it is running (booted, failed, …) and
// persists it, so the UI can show "installed vs available" across restarts.
func agentReport(store FirmwareStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request agentReportRequest
		if !decodeJSON(w, r, &request) {
			return
		}

		request.Version = strings.TrimSpace(request.Version)
		if request.Version == "" {
			writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed",
				"One or more fields are invalid.",
				[]FieldError{{Field: "version", Message: "is required"}})
			return
		}

		state := firmware.DeviceState{
			Version:    request.Version,
			Status:     strings.TrimSpace(request.Status),
			Message:    request.Message,
			ReportedAt: time.Now().UTC(),
		}
		if err := store.SaveDeviceState(state); err != nil {
			// The check-in itself succeeded; only the bookkeeping failed.
			slog.Warn("agent report could not be stored", "error", err, "version", request.Version)
		}

		slog.Info("agent report",
			"version", state.Version,
			"status", state.Status,
			"message", state.Message)
		writeNoContent(w)
	}
}
