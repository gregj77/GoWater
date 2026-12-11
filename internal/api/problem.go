package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// Problem follows RFC 9457 (application/problem+json).
type Problem struct {
	Type   string       `json:"type"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Errors []FieldError `json:"errors,omitempty"`
}

type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	writeProblemWithErrors(w, status, title, detail, nil)
}

func writeProblemWithErrors(w http.ResponseWriter, status int, title, detail string, errors []FieldError) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(Problem{
		Type:   "about:blank",
		Title:  title,
		Status: status,
		Detail: detail,
		Errors: errors,
	}); err != nil {
		slog.Error("cannot encode problem response", "error", err)
	}
}
