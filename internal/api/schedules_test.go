package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/scheduler"
)

type fakeScheduleStore struct {
	items map[string]scheduler.Schedule
	err   error
}

func newFakeScheduleStore(schedules ...scheduler.Schedule) *fakeScheduleStore {
	store := &fakeScheduleStore{items: make(map[string]scheduler.Schedule, len(schedules))}
	for _, schedule := range schedules {
		store.items[schedule.ID] = schedule
	}
	return store
}

func (f *fakeScheduleStore) List() ([]scheduler.Schedule, error) {
	if f.err != nil {
		return nil, f.err
	}
	schedules := make([]scheduler.Schedule, 0, len(f.items))
	for _, schedule := range f.items {
		schedules = append(schedules, schedule)
	}
	return schedules, nil
}

func (f *fakeScheduleStore) Get(id string) (scheduler.Schedule, error) {
	schedule, ok := f.items[id]
	if !ok {
		return scheduler.Schedule{}, fmt.Errorf("%w: %s", scheduler.ErrNotFound, id)
	}
	return schedule, nil
}

func (f *fakeScheduleStore) Save(schedule scheduler.Schedule) error {
	if f.err != nil {
		return f.err
	}
	if !scheduler.ValidID(schedule.ID) {
		return fmt.Errorf("%w: %s", scheduler.ErrInvalidID, schedule.ID)
	}
	f.items[schedule.ID] = schedule
	return nil
}

func (f *fakeScheduleStore) Delete(id string) error {
	if _, ok := f.items[id]; !ok {
		return fmt.Errorf("%w: %s", scheduler.ErrNotFound, id)
	}
	delete(f.items, id)
	return nil
}

func (f *fakeScheduleStore) Dir() string { return "/data/schedules" }

func scheduleRouter(store *fakeScheduleStore) http.Handler {
	return NewRouter(&fakeTank{}, &fakeWriter{}, testIntervals(), time.Now(), WithSchedules(store))
}

const validScheduleBody = `{"id":"boost","name":"Boost",` +
	`"trigger":{"type":"cron","expr":"0 18 * * *","timezone":"Europe/Warsaw"},` +
	`"action":{"type":"set_rule","rule":"hot_water_boost","enabled":true}}`

func TestRouterScheduleListAddsNextRun(t *testing.T) {
	store := newFakeScheduleStore(
		scheduler.Schedule{
			ID: "boost", Name: "Boost",
			Trigger: scheduler.Trigger{Type: scheduler.TriggerCron, Expr: "0 18 * * *", Timezone: "Europe/Warsaw"},
			Action:  scheduler.Action{Type: scheduler.ActionSetRule, Rule: "HOT_WATER_BOOST", Enabled: true},
		},
		scheduler.Schedule{
			ID: "expired", Name: "Expired one-shot",
			Trigger: scheduler.Trigger{Type: scheduler.TriggerOnce, At: "2020-01-01T18:00:00Z"},
			Action:  scheduler.Action{Type: scheduler.ActionSetRule, Rule: "MIN_TEMPERATURE"},
		},
	)

	recorder := httptest.NewRecorder()
	scheduleRouter(store).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/schedules", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body)
	}

	var response struct {
		Schedules []scheduler.Schedule `json:"schedules"`
		Dir       string               `json:"dir"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(response.Schedules) != 2 {
		t.Fatalf("schedules = %d, want 2", len(response.Schedules))
	}
	if response.Dir != "/data/schedules" {
		t.Errorf("dir = %q, want /data/schedules", response.Dir)
	}

	byID := map[string]scheduler.Schedule{}
	for _, schedule := range response.Schedules {
		byID[schedule.ID] = schedule
	}
	if byID["boost"].NextRun == nil {
		t.Error("a cron schedule must expose nextRun")
	}
	if byID["expired"].NextRun != nil {
		t.Error("an expired one-shot must not expose nextRun")
	}
}

func TestRouterScheduleCreate(t *testing.T) {
	store := newFakeScheduleStore()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/schedules", strings.NewReader(validScheduleBody))
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %s)", recorder.Code, recorder.Body)
	}

	stored, ok := store.items["boost"]
	if !ok {
		t.Fatal("schedule was not persisted")
	}
	if stored.Action.Rule != "HOT_WATER_BOOST" {
		t.Errorf("rule = %q, want the canonical HOT_WATER_BOOST", stored.Action.Rule)
	}
	if stored.LastRun != nil || stored.NextRun != nil {
		t.Errorf("client-supplied derived fields must be cleared: %+v", stored)
	}
}

func TestRouterScheduleCreateRejectsInvalidFields(t *testing.T) {
	store := newFakeScheduleStore()
	body := `{"id":"BAD ID","name":"",` +
		`"trigger":{"type":"cron","expr":"nope"},` +
		`"action":{"type":"set_rule","rule":"NOPE"}}`

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/schedules", strings.NewReader(body))
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (body %s)", recorder.Code, recorder.Body)
	}

	var problem Problem
	if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	fields := map[string]bool{}
	for _, field := range problem.Errors {
		fields[field.Field] = true
	}
	for _, expected := range []string{"id", "name", "trigger", "action.rule"} {
		if !fields[expected] {
			t.Errorf("missing validation error for %q (got %+v)", expected, problem.Errors)
		}
	}
}

func TestRouterScheduleCreateConflict(t *testing.T) {
	store := newFakeScheduleStore(scheduler.Schedule{ID: "boost", Name: "existing"})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/schedules", strings.NewReader(validScheduleBody))
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
}

func TestRouterScheduleCreateRejectsPastOnce(t *testing.T) {
	store := newFakeScheduleStore()
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	body := `{"id":"past","name":"Past",` +
		`"trigger":{"type":"once","at":"` + past + `"},` +
		`"action":{"type":"set_rule","rule":"LEGIONELLA","enabled":true}}`

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/schedules", strings.NewReader(body))
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 (body %s)", recorder.Code, recorder.Body)
	}
	if _, ok := store.items["past"]; ok {
		t.Error("a one-shot dated in the past must not be stored")
	}
}

func TestRouterScheduleUpdateTogglesRuleToDisabled(t *testing.T) {
	store := newFakeScheduleStore(scheduler.Schedule{ID: "boost", Name: "Boost"})
	body := `{"id":"ignored","name":"Boost off",` +
		`"trigger":{"type":"once","at":"2026-03-14T18:00:00+01:00"},` +
		`"action":{"type":"set_rule","rule":"HOT_WATER_BOOST","enabled":false}}`

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/schedules/boost", strings.NewReader(body))
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", recorder.Code, recorder.Body)
	}
	stored := store.items["boost"]
	if stored.ID != "boost" {
		t.Errorf("id = %q, want the path id", stored.ID)
	}
	if stored.Action.Enabled {
		t.Error("action.enabled = true, want false (the rule should be disabled)")
	}
	if stored.Name != "Boost off" {
		t.Errorf("name = %q, want Boost off", stored.Name)
	}
}

func TestRouterScheduleUpdateUnknownID(t *testing.T) {
	store := newFakeScheduleStore()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/schedules/ghost", strings.NewReader(validScheduleBody))
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
}

func TestRouterScheduleDelete(t *testing.T) {
	store := newFakeScheduleStore(scheduler.Schedule{ID: "boost", Name: "Boost"})
	router := scheduleRouter(store)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/schedules/boost", nil))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/schedules/boost", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want 404", recorder.Code)
	}
}

func TestRouterScheduleToggleEndpointRemoved(t *testing.T) {
	store := newFakeScheduleStore(scheduler.Schedule{ID: "boost", Name: "Boost"})

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/schedules/boost/toggle", nil)
	scheduleRouter(store).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 for the removed toggle endpoint", recorder.Code)
	}
}

func TestRouterSchedulesUnavailableWithoutStore(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/schedules", nil)
	NewRouter(&fakeTank{}, &fakeWriter{}, testIntervals(), time.Now()).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}

func TestRouterScheduleStoreFailureMapsTo500(t *testing.T) {
	store := newFakeScheduleStore()
	store.err = fmt.Errorf("disk on fire")

	recorder := httptest.NewRecorder()
	scheduleRouter(store).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/schedules", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
}
