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

func TestWriteConfigCommandNewGroup(t *testing.T) {
	var gotGroup, gotParam string
	var gotValue int32
	writer := &fakeWriter{writeConfig: func(group, param string, value int32) error {
		gotGroup, gotParam, gotValue = group, param, value
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/config",
		`{"group":"system","param":"logLevel","value":5}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if gotGroup != "system" || gotParam != "logLevel" || gotValue != 5 {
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

func TestApplyDebugOverrideCommand(t *testing.T) {
	var gotPot int32
	var gotRelay bool
	writer := &fakeWriter{applyDebug: func(pot int32, relay bool) error {
		gotPot, gotRelay = pot, relay
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodPut, "/api/v1/watertank/debug", `{"potStep":100,"relay":true}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if gotPot != 100 || !gotRelay {
		t.Errorf("apply = %d %v, want 100 true", gotPot, gotRelay)
	}
}

func TestReleaseDebugOverrideCommand(t *testing.T) {
	called := false
	writer := &fakeWriter{releaseDebug: func() error {
		called = true
		return nil
	}}

	recorder := performJSON(commandRouter(writer), http.MethodDelete, "/api/v1/watertank/debug", "")
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if !called {
		t.Error("release was not called")
	}
}

func TestWriteRejectsMalformedJSON(t *testing.T) {
	tests := []string{
		`not-json`,
		`{"enabled":true,"extra":true}`,
		`{"enabled":true} {"enabled":true}`,
	}

	for _, body := range tests {
		recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodPut, "/api/v1/watertank/rules/LEGIONELLA", body)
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
		{name: "rule missing enabled", method: http.MethodPut, path: "/api/v1/watertank/rules/LEGIONELLA", body: `{}`, wantField: "enabled"},
		{name: "config missing group", method: http.MethodPut, path: "/api/v1/watertank/config", body: `{"param":"target","value":45}`, wantField: "group"},
		{name: "config blank group", method: http.MethodPut, path: "/api/v1/watertank/config", body: `{"group":"","param":"target","value":45}`, wantField: "group"},
		{name: "config unknown group", method: http.MethodPut, path: "/api/v1/watertank/config", body: `{"group":"nope","param":"target","value":45}`, wantField: "group"},
		{name: "reset negative mask", method: http.MethodPost, path: "/api/v1/watertank/config/reset", body: `{"mask":-1}`, wantField: "mask"},
		{name: "energy missing watts", method: http.MethodPost, path: "/api/v1/energy/balance", body: `{}`, wantField: "watts"},
		{name: "debug pot out of range", method: http.MethodPut, path: "/api/v1/watertank/debug", body: `{"potStep":300,"relay":true}`, wantField: "potStep"},
		{name: "debug missing relay", method: http.MethodPut, path: "/api/v1/watertank/debug", body: `{"potStep":10}`, wantField: "relay"},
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
