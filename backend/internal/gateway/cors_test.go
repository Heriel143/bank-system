package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORSPreflight(t *testing.T) {
	h := cors([]string{"http://localhost:5173", "http://localhost:5174"})(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("a preflight reached the routes")
		}))
	for _, tc := range []struct {
		origin, method string
		allowed        bool
	}{
		{"http://localhost:5173", http.MethodPatch, true}, // the portal edits staff and branches
		{"http://localhost:5174", http.MethodPost, true},  // the customer app's web build
		{"http://evil.example", http.MethodPatch, false},
	} {
		req := httptest.NewRequest(http.MethodOptions, "/v1/staff/branches/x", nil)
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Access-Control-Request-Method", tc.method)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("%s %s: status %d, want 204", tc.origin, tc.method, rec.Code)
		}
		gotOrigin := rec.Header().Get("Access-Control-Allow-Origin")
		methods := rec.Header().Get("Access-Control-Allow-Methods")
		if !tc.allowed {
			if gotOrigin != "" || methods != "" {
				t.Errorf("%s: allowed (origin %q, methods %q), want refused", tc.origin, gotOrigin, methods)
			}
			continue
		}
		if gotOrigin != tc.origin {
			t.Errorf("%s: Allow-Origin = %q", tc.origin, gotOrigin)
		}
		if !strings.Contains(methods, tc.method) {
			t.Errorf("%s: Allow-Methods = %q, want %s in it", tc.origin, methods, tc.method)
		}
	}
}

// A browser app may read a statement's file name, and only an allowed one.
func TestCORSExposesFileName(t *testing.T) {
	h := cors([]string{"http://localhost:5174"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="statement.pdf"`)
	}))
	for origin, want := range map[string]bool{"http://localhost:5174": true, "http://evil.example": false} {
		req := httptest.NewRequest(http.MethodGet, "/v1/accounts/x/statement", nil)
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := strings.Contains(rec.Header().Get("Access-Control-Expose-Headers"), "Content-Disposition"); got != want {
			t.Errorf("%s: exposes Content-Disposition = %v, want %v", origin, got, want)
		}
	}
}
