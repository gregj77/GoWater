package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gregj77/GoWater/internal/service"
)

func commandRouter(writer TankWriter) http.Handler {
	return NewRouter(&fakeTank{}, writer, testIntervals(), time.Now())
}

func performJSON(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	router.ServeHTTP(recorder, request)
	return recorder
}

func decodeProblem(t *testing.T, recorder *httptest.ResponseRecorder) Problem {
	t.Helper()
	var problem Problem
	if err := json.Unmarshal(recorder.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	return problem
}

func TestSetBoilerCommand(t *testing.T) {
	var got string
	writer := &fakeWriter{setBoiler: func(setpoint string) error {
		got = setpoint
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/boiler", `{"setpoint":"REQUEST_55_CELSIUS"}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204; body=%s", recorder.Code, recorder.Body.String())
	}
	if got != "REQUEST_55_CELSIUS" {
		t.Errorf("setpoint = %q", got)
	}
}

func TestSetBoilerValidationProblem(t *testing.T) {
	writer := &fakeWriter{setBoiler: func(string) error {
		return &service.ValidationError{Errors: []service.FieldError{{Field: "setpoint", Message: "unknown"}}}
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/boiler", `{"setpoint":"NOPE"}`)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q", got)
	}
	problem := decodeProblem(t, recorder)
	if len(problem.Errors) != 1 || problem.Errors[0].Field != "setpoint" {
		t.Errorf("errors = %+v", problem.Errors)
	}
}

func TestSetHeatPumpCommand(t *testing.T) {
	var got bool
	writer := &fakeWriter{setHeatPump: func(on bool) error {
		got = on
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/heatpump", `{"on":true}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if !got {
		t.Error("heat pump was not switched on")
	}
}

func TestSetHeatPumpRequiresOn(t *testing.T) {
	recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodPut, "/api/v1/watertank/heatpump", `{}`)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", recorder.Code)
	}
	problem := decodeProblem(t, recorder)
	if len(problem.Errors) != 1 || problem.Errors[0].Field != "on" {
		t.Errorf("errors = %+v", problem.Errors)
	}
}

func TestSetRuleCommand(t *testing.T) {
	var gotName string
	var gotEnabled bool
	writer := &fakeWriter{setRuleEnabled: func(name string, enabled bool) error {
		gotName, gotEnabled = name, enabled
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/rules/LEGIONELLA", `{"enabled":true}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if gotName != "LEGIONELLA" || !gotEnabled {
		t.Errorf("rule command = %q %v", gotName, gotEnabled)
	}
}

func TestWriteConfigCommand(t *testing.T) {
	var gotGroup, gotParam string
	var gotValue int32
	writer := &fakeWriter{writeConfig: func(group, param string, value int32) error {
		gotGroup, gotParam, gotValue = group, param, value
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/config",
		`{"group":"minTemp","param":"target","value":55}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if gotGroup != "minTemp" || gotParam != "target" || gotValue != 55 {
		t.Errorf("config command = %q %q %d", gotGroup, gotParam, gotValue)
	}
}

func TestWriteConfigRequiresFields(t *testing.T) {
	recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodPut, "/api/v1/watertank/config", `{"group":"minTemp"}`)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", recorder.Code)
	}
	problem := decodeProblem(t, recorder)
	if len(problem.Errors) != 2 {
		t.Errorf("errors = %+v, want param and value", problem.Errors)
	}
}

func TestResetConfigCommand(t *testing.T) {
	var got int32
	writer := &fakeWriter{resetConfig: func(mask int32) error {
		got = mask
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPost, "/api/v1/watertank/config/reset", `{"mask":65535}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if got != 65535 {
		t.Errorf("mask = %d, want 65535", got)
	}
}

func TestNotifyEnergyCommand(t *testing.T) {
	var got int32
	writer := &fakeWriter{notifyEnergy: func(watts int32) error {
		got = watts
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPost, "/api/v1/energy/balance", `{"watts":-700}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if got != -700 {
		t.Errorf("watts = %d, want -700", got)
	}
}

func TestWriteRejectsMalformedJSON(t *testing.T) {
	tests := []string{
		`not-json`,
		`{"setpoint":"REQUEST_55_CELSIUS","extra":true}`,
		`{"setpoint":"REQUEST_55_CELSIUS"} {"setpoint":"REQUEST_55_CELSIUS"}`,
	}

	for _, body := range tests {
		recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodPut, "/api/v1/watertank/boiler", body)
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want 400", body, recorder.Code)
		}
	}
}

func TestValidatorRules(t *testing.T) {
	tests := []struct {
		name      string
		method    string
		path      string
		body      string
		wantField string
	}{
		{name: "boiler unknown setpoint", method: http.MethodPut, path: "/api/v1/watertank/boiler", body: `{"setpoint":"REQUEST_99_CELSIUS"}`, wantField: "setpoint"},
		{name: "heatpump missing on", method: http.MethodPut, path: "/api/v1/watertank/heatpump", body: `{}`, wantField: "on"},
		{name: "rule missing enabled", method: http.MethodPut, path: "/api/v1/watertank/rules/LEGIONELLA", body: `{}`, wantField: "enabled"},
		{name: "config missing group", method: http.MethodPut, path: "/api/v1/watertank/config", body: `{"param":"target","value":45}`, wantField: "group"},
		{name: "config blank group", method: http.MethodPut, path: "/api/v1/watertank/config", body: `{"group":"","param":"target","value":45}`, wantField: "group"},
		{name: "config unknown group", method: http.MethodPut, path: "/api/v1/watertank/config", body: `{"group":"nope","param":"target","value":45}`, wantField: "group"},
		{name: "reset negative mask", method: http.MethodPost, path: "/api/v1/watertank/config/reset", body: `{"mask":-1}`, wantField: "mask"},
		{name: "energy missing watts", method: http.MethodPost, path: "/api/v1/energy/balance", body: `{}`, wantField: "watts"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := performJSON(commandRouter(&fakeWriter{}), test.method, test.path, test.body)
			if recorder.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body=%s", recorder.Code, recorder.Body.String())
			}
			problem := decodeProblem(t, recorder)
			found := false
			for _, field := range problem.Errors {
				if field.Field == test.wantField {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("errors = %+v, want field %q", problem.Errors, test.wantField)
			}
		})
	}
}

func TestSetRuleErrorMapping(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "unknown", err: fmt.Errorf("%w: NOPE", service.ErrUnknownRule), want: http.StatusNotFound},
		{name: "unavailable", err: service.ErrRulesUnavailable, want: http.StatusServiceUnavailable},
		{name: "timeout", err: service.ErrUpstreamTimeout, want: http.StatusGatewayTimeout},
		{name: "upstream", err: service.ErrUpstreamUnavailable, want: http.StatusServiceUnavailable},
		{name: "rejected", err: service.ErrUpstreamRejected, want: http.StatusBadGateway},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			writer := &fakeWriter{setRuleEnabled: func(string, bool) error { return test.err }}
			recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/rules/LEGIONELLA", `{"enabled":false}`)
			if recorder.Code != test.want {
				t.Errorf("status = %d, want %d", recorder.Code, test.want)
			}
		})
	}
}
