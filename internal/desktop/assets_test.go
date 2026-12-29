package desktop

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAssetMiddlewarePreservesRangeAndRoutes(t *testing.T) {
	content := []byte("0123456789")
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/assets/id/content" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeContent(w, r, "synthetic.mp4", time.Time{}, bytes.NewReader(content))
	})
	static := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("app-shell")) })
	handler := AssetMiddleware(api)(static)
	req := httptest.NewRequest("GET", "/api/v1/assets/id/content", nil)
	req.Header.Set("Range", "bytes=3-6")
	out := httptest.NewRecorder()
	handler.ServeHTTP(out, req)
	if out.Code != 206 || out.Body.String() != "3456" || out.Header().Get("Content-Range") != "bytes 3-6/10" {
		t.Fatalf("bad media range %d %q %+v", out.Code, out.Body.String(), out.Header())
	}
	for _, path := range []string{"/api/v10", "/api/private"} {
		out = httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest("GET", path, nil))
		if out.Code != 404 {
			t.Fatalf("non-v1 API fell through to UI: %s %d", path, out.Code)
		}
	}
	out = httptest.NewRecorder()
	handler.ServeHTTP(out, httptest.NewRequest("GET", "/", nil))
	if out.Body.String() != "app-shell" || out.Header().Get("Content-Security-Policy") != contentSecurityPolicy {
		t.Fatal("static shell lost or local CSP missing")
	}
}
