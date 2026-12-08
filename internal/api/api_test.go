package api

import (
	"net/http/httptest"
	"testing"
)

func TestParseQuery(t *testing.T) {
	tests := []struct {
		name, query           string
		wantErr               bool
		wantLimit, wantOffset int
	}{{"defaults", "", false, 100, 0}, {"bounds", "?limit=200&offset=25", false, 200, 25}, {"invalid date", "?start_date=2025-02-30", true, 0, 0}, {"reversed", "?start_date=2025-03-02&end_date=2025-03-01", true, 0, 0}, {"too many", "?limit=501", true, 0, 0}, {"unknown", "?sql=drop", true, 0, 0}, {"bad identifier", "?work_id=x%27%20OR%201%3D1", true, 0, 0}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/api/v1/works"+tt.query, nil)
			_, limit, offset, err := parseQuery(r, 500)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error=%v wantErr=%v", err, tt.wantErr)
			}
			if !tt.wantErr && (limit != tt.wantLimit || offset != tt.wantOffset) {
				t.Fatalf("got limit=%d offset=%d", limit, offset)
			}
		})
	}
}

func TestUnavailableWarehouseAndRequestID(t *testing.T) {
	h := New(nil, Config{}).Router()
	r := httptest.NewRequest("GET", "/api/v1/overview", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Fatal("request id response header missing")
	}
}

func TestHealthAndReadiness(t *testing.T) {
	h := New(nil, Config{}).Router()
	for _, tc := range []struct {
		path   string
		status int
	}{{"/healthz", 200}, {"/readyz", 503}, {"/api/v1/openapi.json", 200}} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
			if w.Code != tc.status {
				t.Fatalf("status=%d want=%d", w.Code, tc.status)
			}
		})
	}
}

func TestCORSAllowlist(t *testing.T) {
	h := New(nil, Config{AllowedOrigins: []string{"https://example.test"}}).Router()
	allowed := httptest.NewRecorder()
	req := httptest.NewRequest("OPTIONS", "/api/v1/overview", nil)
	req.Header.Set("Origin", "https://example.test")
	h.ServeHTTP(allowed, req)
	if allowed.Code != 204 || allowed.Header().Get("Access-Control-Allow-Origin") != "https://example.test" {
		t.Fatalf("allowed origin: status=%d headers=%v", allowed.Code, allowed.Header())
	}
	denied := httptest.NewRecorder()
	req = httptest.NewRequest("GET", "/healthz", nil)
	req.Header.Set("Origin", "https://bad.test")
	h.ServeHTTP(denied, req)
	if denied.Code != 403 {
		t.Fatalf("denied origin status=%d", denied.Code)
	}
}

func TestSwapDBInvalidatesCacheAndUpdatesSnapshot(t *testing.T) {
	a := New(nil, Config{SnapshotID: "snap-1"})
	a.cacheResponse("overview|snap-1|", []byte(`{"data":[]}`))
	if _, ok := a.cached("overview|snap-1|"); !ok {
		t.Fatal("expected cached entry before SwapDB")
	}
	a.SwapDB(nil, "snap-2")
	if _, ok := a.cached("overview|snap-1|"); ok {
		t.Fatal("expected cache to be invalidated after SwapDB")
	}
	if _, snap := a.currentDB(); snap != "snap-2" {
		t.Fatalf("expected snapshot snap-2, got %q", snap)
	}
}
