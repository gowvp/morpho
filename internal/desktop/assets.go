package desktop

import (
	"net/http"
	"strings"
)

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; media-src 'self' blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// AssetMiddleware handles studio API calls directly inside the Wails resource
// server. No HTTP listener, loopback port, or external browser is created.
func AssetMiddleware(api http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			if path == "/api/v1" || strings.HasPrefix(path, "/api/v1/") {
				// Preserve method, request body, Range/conditional headers
				// and response status. The core API owns media authorization.
				api.ServeHTTP(w, r)
				return
			}
			if path == "/api" || strings.HasPrefix(path, "/api/") {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
			w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			next.ServeHTTP(w, r)
		})
	}
}
