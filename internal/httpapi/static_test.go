package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestStaticUI(t *testing.T) {
	srv := newTestServer()

	tests := []struct {
		name        string
		target      string
		wantStatus  int
		wantType    string // substring of Content-Type
		wantBodySub string
	}{
		{"index at root", "/", http.StatusOK, "text/html", "Proximity Service"},
		{"app script", "/app.js", http.StatusOK, "javascript", "/v1/search/nearby"},
		{"stylesheet", "/style.css", http.StatusOK, "text/css", "#sidebar"},
		{"missing file", "/nope.js", http.StatusNotFound, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, srv, http.MethodGet, tt.target, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("GET %s returned %d, want %d", tt.target, rec.Code, tt.wantStatus)
			}
			if ct := rec.Header().Get("Content-Type"); tt.wantType != "" && !strings.Contains(ct, tt.wantType) {
				t.Errorf("GET %s Content-Type = %q, want it to contain %q", tt.target, ct, tt.wantType)
			}
			if tt.wantBodySub != "" && !strings.Contains(rec.Body.String(), tt.wantBodySub) {
				t.Errorf("GET %s body does not contain %q", tt.target, tt.wantBodySub)
			}
		})
	}
}

// The catch-all "GET /" static route must not shadow the more specific API
// and health patterns.
func TestStaticDoesNotShadowAPI(t *testing.T) {
	srv := newTestServer()

	rec := do(t, srv, http.MethodGet, "/v1/search/nearby?latitude=37.79&longitude=-122.40&radius=1000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("search returned %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("search Content-Type = %q, want application/json", ct)
	}

	rec = do(t, srv, http.MethodGet, "/health", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health returned %d, want 200", rec.Code)
	}
}
