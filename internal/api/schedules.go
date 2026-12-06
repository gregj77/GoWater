package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gregj77/GoWater/internal/models"
	"github.com/gregj77/GoWater/internal/scheduler"
)

// ScheduleStore is the persistence side of the schedule CRUD API, implemented by
// scheduler.Store.
type ScheduleStore interface {
	List() ([]scheduler.Schedule, error)
	Get(id string) (scheduler.Schedule, error)
	Save(schedule scheduler.Schedule) error
	Delete(id string) error
	Dir() string
}

type schedulesResponse struct {
	Schedules []scheduler.Schedule `json:"schedules"`
	Dir       string               `json:"dir,omitempty"`
}

// Schedules lists every stored schedule (one JSON file each) with its next run.
func (h *Handler) Schedules(w http.ResponseWriter, r *http.Request) {
	if !h.schedulesReady(w) {
		return
	}

	schedules, err := h.schedules.List()
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	if schedules == nil {
		schedules = []scheduler.Schedule{}
	}

	now := h.now()
	for index := range schedules {
		h.decorate(&schedules[index], now)
	}

	writeJSON(w, http.StatusOK, schedulesResponse{Schedules: schedules, Dir: h.schedules.Dir()})
}

func (h *Handler) CreateSchedule(w http.ResponseWriter, r *http.Request) {
	if !h.schedulesReady(w) {
		return
	}

	var request scheduler.Schedule
	if !decodeJSON(w, r, &request) {
		return
	}
	if !validateSchedule(w, &request) {
		return
	}
	// A one-shot whose moment already passed would be stored and never run.
	if request.Trigger.Type == scheduler.TriggerOnce {
		if at, err := request.Trigger.OnceAt(); err == nil && !at.After(h.now()) {
			writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed",
				"One or more fields are invalid.",
				[]FieldError{{Field: "trigger.at", Message: "must be in the future"}})
			return
		}
	}

	if _, err := h.schedules.Get(request.ID); err == nil {
		writeProblemWithErrors(w, http.StatusConflict, "Schedule already exists",
			"A schedule with this id already exists.",
			[]FieldError{{Field: "id", Message: "is already used"}})
		return
	} else if !errors.Is(err, scheduler.ErrNotFound) {
		writeScheduleError(w, err)
		return
	}

	request.LastRun = nil
	request.NextRun = nil
	if err := h.schedules.Save(request); err != nil {
		writeScheduleError(w, err)
		return
	}

	h.decorate(&request, h.now())
	writeJSON(w, http.StatusCreated, request)
}

func (h *Handler) UpdateSchedule(w http.ResponseWriter, r *http.Request) {
	if !h.schedulesReady(w) {
		return
	}

	id := chi.URLParam(r, "id")
	var request scheduler.Schedule
	if !decodeJSON(w, r, &request) {
		return
	}
	request.ID = id
	if !validateSchedule(w, &request) {
		return
	}

	existing, err := h.schedules.Get(id)
	if err != nil {
		writeScheduleError(w, err)
		return
	}

	// The one-shot run history is owned by the scheduler, not the editor.
	request.LastRun = existing.LastRun
	request.NextRun = nil
	if err := h.schedules.Save(request); err != nil {
		writeScheduleError(w, err)
		return
	}

	h.decorate(&request, h.now())
	writeJSON(w, http.StatusOK, request)
}

func (h *Handler) DeleteSchedule(w http.ResponseWriter, r *http.Request) {
	if !h.schedulesReady(w) {
		return
	}
	if err := h.schedules.Delete(chi.URLParam(r, "id")); err != nil {
		writeScheduleError(w, err)
		return
	}
	writeNoContent(w)
}

// decorate adds the derived next-run timestamp; a one-shot that already ran (or
// expired) has none.
func (h *Handler) decorate(schedule *scheduler.Schedule, now time.Time) {
	schedule.NextRun = nil
	next, err := schedule.Trigger.Next(now)
	if err != nil || next.IsZero() {
		return
	}
	utc := next.UTC()
	schedule.NextRun = &utc
}

func validateSchedule(w http.ResponseWriter, schedule *scheduler.Schedule) bool {
	schedule.ID = strings.TrimSpace(schedule.ID)
	schedule.Name = strings.TrimSpace(schedule.Name)
	schedule.Trigger.Type = strings.ToLower(strings.TrimSpace(schedule.Trigger.Type))
	schedule.Action.Type = strings.ToLower(strings.TrimSpace(schedule.Action.Type))

	fields := make([]FieldError, 0, 4)

	if schedule.ID == "" {
		fields = append(fields, FieldError{Field: "id", Message: "is required"})
	} else if !scheduler.ValidID(schedule.ID) {
		fields = append(fields, FieldError{Field: "id", Message: "must match [a-z0-9][a-z0-9._-]* and be at most 64 characters"})
	}
	if schedule.Name == "" {
		fields = append(fields, FieldError{Field: "name", Message: "must not be blank"})
	}
	if err := schedule.Trigger.Validate(); err != nil {
		fields = append(fields, FieldError{Field: "trigger", Message: err.Error()})
	}
	if schedule.Action.Type != scheduler.ActionSetRule {
		fields = append(fields, FieldError{Field: "action.type", Message: "must be " + scheduler.ActionSetRule})
	} else if spec, ok := models.LookupRule(schedule.Action.Rule); !ok {
		fields = append(fields, FieldError{Field: "action.rule", Message: "must be a known rule"})
	} else {
		schedule.Action.Rule = spec.Name
	}

	if len(fields) > 0 {
		writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed",
			"One or more fields are invalid.", fields)
		return false
	}
	return true
}

func writeScheduleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, scheduler.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "Schedule not found", "No schedule matches the requested id.")
	case errors.Is(err, scheduler.ErrInvalidID):
		writeProblemWithErrors(w, http.StatusUnprocessableEntity, "Validation failed",
			"One or more fields are invalid.",
			[]FieldError{{Field: "id", Message: "must match [a-z0-9][a-z0-9._-]* and be at most 64 characters"}})
	default:
		slog.Warn("schedule store failed", "error", err)
		writeProblem(w, http.StatusInternalServerError, "Schedule store failed",
			"The schedules directory could not be updated.")
	}
}

func (h *Handler) schedulesReady(w http.ResponseWriter) bool {
	if h.schedules == nil {
		writeProblem(w, http.StatusServiceUnavailable, "Schedules unavailable", "The schedule store is not configured.")
		return false
	}
	return true
}
