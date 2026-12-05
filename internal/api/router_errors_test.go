package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouterReturnsProblemForNotFound(t *testing.T) {
	recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodGet, "/api/v1/nope", "")
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q", got)
	}
	problem := decodeProblem(t, recorder)
	if problem.Status != http.StatusNotFound {
		t.Errorf("problem status = %d", problem.Status)
	}
}

func TestRouterReturnsProblemForMethodNotAllowed(t *testing.T) {
	recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodDelete, "/api/v1/watertank/boiler", "")
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q", got)
	}
}

func TestRecoveryReturnsProblem(t *testing.T) {
	handler := Recovery(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/panic", nil)

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("content type = %q", got)
	}
}
