package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/gregj77/GoWater/internal/metrics"
)

// RequestLogger logs every request and records HTTP metrics. The route label
// uses the chi route pattern (low cardinality), not the raw URL.
func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(wrapped, r)

		route := "unmatched"
		if pattern := chi.RouteContext(r.Context()).RoutePattern(); pattern != "" {
			route = pattern
		}

		status := wrapped.Status()
		if status == 0 {
			status = http.StatusOK
		}

		duration := time.Since(start)
		metrics.ObserveHTTPRequest(r.Method, route, status, duration.Seconds())
		slog.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"route", route,
			"status", status,
			"duration", duration,
		)
	})
}
