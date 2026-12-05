package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/gregj77/GoWater/internal/config"
)

func NewRouter(tank TankReader, intervals config.ReadIntervals, startedAt time.Time) http.Handler {
	handler := NewHandler(tank, intervals)

	router := chi.NewRouter()
	router.Use(chimiddleware.RequestID)
	router.Use(chimiddleware.RealIP)
	router.Use(RequestLogger)
	router.Use(chimiddleware.Recoverer)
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
	router.Route("/api/v1", func(r chi.Router) {
		r.Get("/watertank/status", handler.Status)
		r.Get("/watertank/rules", handler.Rules)
		r.Get("/watertank/config", handler.Config)
		r.Get("/energy/current", handler.Energy)
	})

	return router
}
