package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthyHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	healthyHandler(rec, httptest.NewRequest(http.MethodGet, "/-/healthy", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("got status %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); body != "Healthy" {
		t.Errorf("got body %q, want %q", body, "Healthy")
	}
}
