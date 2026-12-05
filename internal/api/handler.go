package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
)

// TankReader is the query-side view consumed by HTTP handlers. It is
// implemented by service.TankService and can be faked in tests.
type TankReader interface {
	GetStatus() models.WaterTankStatus
	StatusUpdatedAt() time.Time
	GetRules() []models.RuleStatus
	RulesUpdatedAt() time.Time
	GetConfig() models.WaterTankConfig
	ConfigUpdatedAt() time.Time
	GetEnergy() int32
	EnergyUpdatedAt() time.Time
}

type Handler struct {
	tank      TankReader
	intervals config.ReadIntervals
	now       func() time.Time
}

func NewHandler(tank TankReader, intervals config.ReadIntervals) *Handler {
	return &Handler{tank: tank, intervals: intervals, now: time.Now}
}

type Meta struct {
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	AgeSeconds int64      `json:"ageSeconds"`
	Freshness  string     `json:"freshness"`
}

type statusResponse struct {
	models.WaterTankStatus
	Meta Meta `json:"meta"`
}

func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	updatedAt := h.tank.StatusUpdatedAt()
	if updatedAt.IsZero() {
		writeProblem(w, http.StatusServiceUnavailable, "Status unavailable", "Water tank status is not available yet.")
		return
	}

	writeJSON(w, http.StatusOK, statusResponse{
		WaterTankStatus: h.tank.GetStatus(),
		Meta:            h.meta(updatedAt, h.intervals.Status),
	})
}

type rulesResponse struct {
	Rules []models.RuleStatus `json:"rules"`
	Meta  Meta                `json:"meta"`
}

func (h *Handler) Rules(w http.ResponseWriter, r *http.Request) {
	updatedAt := h.tank.RulesUpdatedAt()
	if updatedAt.IsZero() {
		writeProblem(w, http.StatusServiceUnavailable, "Rules unavailable", "Water tank rules are not available yet.")
		return
	}

	writeJSON(w, http.StatusOK, rulesResponse{
		Rules: h.tank.GetRules(),
		Meta:  h.meta(updatedAt, h.intervals.Rules),
	})
}

type configResponse struct {
	models.WaterTankConfig
	Meta Meta `json:"meta"`
}

func (h *Handler) Config(w http.ResponseWriter, r *http.Request) {
	updatedAt := h.tank.ConfigUpdatedAt()
	if updatedAt.IsZero() {
		writeProblem(w, http.StatusServiceUnavailable, "Configuration unavailable", "Water tank configuration is not available yet.")
		return
	}

	writeJSON(w, http.StatusOK, configResponse{
		WaterTankConfig: h.tank.GetConfig(),
		Meta:            h.meta(updatedAt, h.intervals.Config),
	})
}

type energyResponse struct {
	Watts int32 `json:"watts"`
	Meta  Meta  `json:"meta"`
}

func (h *Handler) Energy(w http.ResponseWriter, r *http.Request) {
	updatedAt := h.tank.EnergyUpdatedAt()
	if updatedAt.IsZero() {
		writeProblem(w, http.StatusServiceUnavailable, "Energy unavailable", "Current energy balance is not available yet.")
		return
	}

	writeJSON(w, http.StatusOK, energyResponse{
		Watts: h.tank.GetEnergy(),
		Meta:  h.meta(updatedAt, h.intervals.Energy),
	})
}

func (h *Handler) meta(updatedAt time.Time, interval time.Duration) Meta {
	if updatedAt.IsZero() {
		return Meta{Freshness: "unknown"}
	}

	age := h.now().Sub(updatedAt)
	if age < 0 {
		age = 0
	}

	freshness := "old"
	switch {
	case age <= time.Duration(float64(interval)*1.1):
		freshness = "fresh"
	case age <= 3*interval:
		freshness = "delayed"
	}

	utc := updatedAt.UTC()
	return Meta{
		UpdatedAt:  &utc,
		AgeSeconds: int64(age.Seconds()),
		Freshness:  freshness,
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("cannot encode response", "error", err)
	}
}
