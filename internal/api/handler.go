package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gregj77/GoWater/internal/config"
	"github.com/gregj77/GoWater/internal/models"
	"github.com/gregj77/GoWater/internal/service"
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

// TankWriter is the command-side view consumed by HTTP handlers. Validation
// and cache coherence are implemented in service.TankCommander.
type TankWriter interface {
	SetBoiler(ctx context.Context, setpoint string) error
	SetHeatPump(ctx context.Context, on bool) error
	SetRuleEnabled(ctx context.Context, name string, enabled bool) error
	WriteConfig(ctx context.Context, group, param string, value int32) error
	ResetConfig(ctx context.Context, mask int32) error
	NotifyEnergy(ctx context.Context, watts int32) error
}

type Handler struct {
	tank      TankReader
	writer    TankWriter
	intervals config.ReadIntervals
	now       func() time.Time
}

func NewHandler(tank TankReader, writer TankWriter, intervals config.ReadIntervals) *Handler {
	return &Handler{tank: tank, writer: writer, intervals: intervals, now: time.Now}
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

type boilerCommandRequest struct {
	Setpoint string `json:"setpoint" validate:"required,boilersetpoint"`
}

func (h *Handler) SetBoiler(w http.ResponseWriter, r *http.Request) {
	if !h.writerReady(w) {
		return
	}
	var request boilerCommandRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateRequest(w, &request) {
		return
	}
	if err := h.writer.SetBoiler(r.Context(), request.Setpoint); err != nil {
		writeCommandError(w, r, err)
		return
	}
	writeNoContent(w)
}

type heatPumpCommandRequest struct {
	On *bool `json:"on" validate:"required"`
}

func (h *Handler) SetHeatPump(w http.ResponseWriter, r *http.Request) {
	if !h.writerReady(w) {
		return
	}
	var request heatPumpCommandRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateRequest(w, &request) {
		return
	}
	if err := h.writer.SetHeatPump(r.Context(), *request.On); err != nil {
		writeCommandError(w, r, err)
		return
	}
	writeNoContent(w)
}

type ruleCommandRequest struct {
	Enabled *bool `json:"enabled" validate:"required"`
}

func (h *Handler) SetRule(w http.ResponseWriter, r *http.Request) {
	if !h.writerReady(w) {
		return
	}
	var request ruleCommandRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateRequest(w, &request) {
		return
	}
	if err := h.writer.SetRuleEnabled(r.Context(), chi.URLParam(r, "name"), *request.Enabled); err != nil {
		writeCommandError(w, r, err)
		return
	}
	writeNoContent(w)
}

type configCommandRequest struct {
	Group *string `json:"group" validate:"required,notblank,configgroup"`
	Param *string `json:"param" validate:"required,notblank"`
	Value *int32  `json:"value" validate:"required"`
}

func (h *Handler) WriteConfig(w http.ResponseWriter, r *http.Request) {
	if !h.writerReady(w) {
		return
	}
	var request configCommandRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateRequest(w, &request) {
		return
	}

	if err := h.writer.WriteConfig(r.Context(), *request.Group, *request.Param, *request.Value); err != nil {
		writeCommandError(w, r, err)
		return
	}
	writeNoContent(w)
}

type resetConfigRequest struct {
	Mask *int32 `json:"mask" validate:"required,min=0,max=65535"`
}

func (h *Handler) ResetConfig(w http.ResponseWriter, r *http.Request) {
	if !h.writerReady(w) {
		return
	}
	var request resetConfigRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateRequest(w, &request) {
		return
	}
	if err := h.writer.ResetConfig(r.Context(), *request.Mask); err != nil {
		writeCommandError(w, r, err)
		return
	}
	writeNoContent(w)
}

type energyCommandRequest struct {
	Watts *int32 `json:"watts" validate:"required"`
}

func (h *Handler) NotifyEnergy(w http.ResponseWriter, r *http.Request) {
	if !h.writerReady(w) {
		return
	}
	var request energyCommandRequest
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateRequest(w, &request) {
		return
	}
	if err := h.writer.NotifyEnergy(r.Context(), *request.Watts); err != nil {
		writeCommandError(w, r, err)
		return
	}
	writeNoContent(w)
}

func (h *Handler) writerReady(w http.ResponseWriter) bool {
	if h.writer == nil {
		writeProblem(w, http.StatusServiceUnavailable, "Writes unavailable", "The write path is not configured.")
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "Request body too large", "JSON body must be at most 1 MiB.")
			return false
		}
		slog.Debug("invalid JSON request", "error", err)
		writeProblem(w, http.StatusBadRequest, "Invalid request body", "Request body must be valid JSON with known fields.")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "Invalid request body", "Request body must contain exactly one JSON object.")
		return false
	}
	return true
}

func writeCommandError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return
	}

	slog.Warn("write command failed", "error", err)

	var validation *service.ValidationError
	switch {
	case errors.As(err, &validation):
		fields := make([]FieldError, 0, len(validation.Errors))
		for _, field := range validation.Errors {
			fields = append(fields, FieldError{Field: field.Field, Message: field.Message})
		}
		writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed", "One or more fields are invalid.", fields)
	case errors.Is(err, service.ErrUnknownRule):
		writeProblem(w, http.StatusNotFound, "Unknown rule", "The requested rule is not exposed by the adapter.")
	case errors.Is(err, service.ErrRulesUnavailable):
		writeProblem(w, http.StatusServiceUnavailable, "Rules unavailable", "Rules must be loaded before changing them.")
	case errors.Is(err, service.ErrUpstreamTimeout):
		writeProblem(w, http.StatusGatewayTimeout, "Adapter timeout", "The adapter did not respond before the deadline.")
	case errors.Is(err, service.ErrUpstreamUnavailable):
		writeProblem(w, http.StatusServiceUnavailable, "Adapter unavailable", "The adapter is temporarily unavailable.")
	case errors.Is(err, service.ErrUpstreamRejected):
		writeProblem(w, http.StatusBadGateway, "Adapter rejected command", "The adapter rejected the command.")
	default:
		writeProblem(w, http.StatusBadGateway, "Adapter command failed", "The adapter did not apply the command.")
	}
}

func writeNoContent(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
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
