package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tornsuggest/internal/config"
	"tornsuggest/internal/suggest"
)

func TestHealthAndSuggestCORS(t *testing.T) {
	s := New(config.Config{Port: 8787}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"ok\":true}\n" {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://www.torn.com" {
		t.Fatalf("cors %s", got)
	}

	req = httptest.NewRequest(http.MethodOptions, "/suggest", nil)
	rec = httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("options suggest %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, OPTIONS" {
		t.Fatalf("allow methods %s", got)
	}

	req = httptest.NewRequest(http.MethodOptions, "/market.json", nil)
	rec = httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("options %d", rec.Code)
	}
}

func TestLocalOnlyRoutesHaveNoCORS(t *testing.T) {
	s := New(config.Config{Port: 8787}, nil, nil)
	for _, path := range []string{"/full-prompt", "/cursor-suggestion"} {
		req := httptest.NewRequest(http.MethodOptions, path, nil)
		rec := httptest.NewRecorder()
		s.srv.Handler.ServeHTTP(rec, req)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("%s cors %q", path, got)
		}
	}
}

func TestCursorSuggestionBadBody(t *testing.T) {
	s := New(config.Config{Port: 8787}, nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/cursor-suggestion", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "model is required") {
		t.Fatalf("body %s", rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("cors %q", got)
	}
}

func TestFullPromptNotFound(t *testing.T) {
	s := New(config.Config{Port: 8787}, nil, nil)
	s.buildPrompt = func(context.Context) (suggest.Built, error) {
		return suggest.Built{}, nil
	}
	req := httptest.NewRequest(http.MethodGet, "/full-prompt", nil)
	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("cors %q", got)
	}
}
