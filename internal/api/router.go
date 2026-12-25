package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/ui"
)

// Option customises the handler built by NewRouter.
type Option func(*Handler)

// WithSchedules enables the schedule CRUD endpoints backed by a store.
func WithSchedules(store ScheduleStore) Option {
	return func(handler *Handler) { handler.schedules = store }
}

// WithFirmware enables the firmware repository endpoints backed by a store.
func WithFirmware(store FirmwareStore) Option {
	return func(handler *Handler) { handler.firmware = store }
}

func NewRouter(tank TankReader, writer TankWriter, intervals config.ReadIntervals, startedAt time.Time, opts ...Option) http.Handler {
	handler := NewHandler(tank, writer, intervals)
	for _, opt := range opts {
		opt(handler)
	}

	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Use(chimiddleware.RealIP)
	router.Use(RequestLogger)
	router.Use(Recovery)
	router.Use(cors.Handler(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{
			http.MethodGet,
			http.MethodPost,
			http.MethodPut,
			http.MethodDelete,
			http.MethodOptions,
		},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Forwarded-For"},
		MaxAge:         300,
	}))

	router.Get("/health", HealthHandler(startedAt))

	webHandler := ui.Handler()
	router.Method(http.MethodGet, "/", webHandler)
	router.Method(http.MethodGet, "/index.html", webHandler)
	router.Handle("/assets/*", webHandler)

	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, http.StatusNotFound, "Not found", "No route matches the request.")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, http.StatusMethodNotAllowed, "Method not allowed", "The route does not support this HTTP method.")
	})
	router.Route("/api/v1", func(r chi.Router) {
		r.Get("/watertank/status", handler.Status)
		r.Get("/watertank/rules", handler.Rules)
		r.Get("/watertank/config", handler.Config)
		r.Get("/energy/current", handler.Energy)
		r.Get("/energy/history", handler.EnergyHistory)

		r.Put("/watertank/rules/{name}", handler.SetRule)
		r.Put("/watertank/config", handler.WriteConfig)
		r.Post("/watertank/config/reset", handler.ResetConfig)
		r.Put("/watertank/debug", handler.ApplyDebugOverride)
		r.Delete("/watertank/debug", handler.ReleaseDebugOverride)
		r.Post("/energy/balance", handler.NotifyEnergy)

		r.Get("/schedules", handler.Schedules)
		r.Post("/schedules", handler.CreateSchedule)
		r.Put("/schedules/{id}", handler.UpdateSchedule)
		r.Delete("/schedules/{id}", handler.DeleteSchedule)

		r.Get("/firmware", handler.Firmware)
		r.Post("/firmware", handler.UploadFirmware)
		r.Get("/firmware/{version}/bin", handler.DownloadFirmware)
		r.Delete("/firmware/{version}", handler.DeleteFirmware)
	})

	return router
}
