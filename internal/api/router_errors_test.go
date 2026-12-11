package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
	recorder := performJSON(commandRouter(&fakeWriter{}), http.MethodDelete, "/api/v1/watertank/rules/LEGIONELLA", "")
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
func TestRouterServesUI(t *testing.T) {
	router := commandRouter(&fakeWriter{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("content type = %q", got)
	}
	if !strings.Contains(recorder.Body.String(), "GoWater") {
		t.Error("index does not contain the app name")
	}
}

func TestRouterServesUIAssets(t *testing.T) {
	router := commandRouter(&fakeWriter{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "GoWater") {
		t.Error("app.js does not look like the UI bundle")
	}
}
