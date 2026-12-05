// Package api contains HTTP handlers and routing for the GoWater REST API.
package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gregj77/GoWater/internal/version"
)

type HealthResponse struct {
	Status string `json:"status"`
	version.Info
	StartedAt     time.Time `json:"startedAt"`
	UptimeSeconds int64     `json:"uptimeSeconds"`
}

// HealthHandler reports liveness and build metadata. It always returns 200
// while the process is running; dependency readiness belongs to /ready.
func HealthHandler(startedAt time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)

		_ = json.NewEncoder(w).Encode(HealthResponse{
			Status:        "ok",
			Info:          version.Get(),
			StartedAt:     startedAt.UTC(),
			UptimeSeconds: int64(time.Since(startedAt).Seconds()),
		})
	}
}
