package desktop

import (
	"bytes"
	"encoding/json/v2"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/web/studioapi"
)

// Exercise the actual Gin handler behind the Wails asset middleware, with
// native-scheme URLs and an independent SQLite library. No network listener.
func TestActualStudioAPIThroughAssetMiddleware(t *testing.T) {
	core, cleanup := openTestCore(t, t.TempDir())
	defer cleanup()
	h := AssetMiddleware(studioapi.New(core))(http.NotFoundHandler())
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetRGBA(x, y, color.RGBA{R: 40, G: uint8(y * 13), B: uint8(x * 13), A: 255})
		}
	}
	var original bytes.Buffer
	if err := png.Encode(&original, img); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name, base, origin string
		allowed            bool
		writeHeader        bool
	}{
		{"native custom scheme", "wails://wails", "wails://wails", true, true},
		{"native WebView2 host", "http://wails.localhost", "http://wails.localhost", true, true},
		{"external origin", "wails://wails", "https://untrusted.invalid", false, true},
		{"missing operation marker", "wails://wails", "wails://wails", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var b bytes.Buffer
			form := multipart.NewWriter(&b)
			part, err := form.CreateFormFile("file", "synthetic.png")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = part.Write(original.Bytes()); err != nil {
				t.Fatal(err)
			}
			if err = form.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", test.base+"/api/v1/assets", &b)
			req.Header.Set("Content-Type", form.FormDataContentType())
			req.Header.Set("Origin", test.origin)
			if test.writeHeader {
				req.Header.Set("X-AIGC-Studio", "1")
			}
			out := httptest.NewRecorder()
			h.ServeHTTP(out, req)
			if !test.allowed {
				if out.Code != 403 {
					t.Fatalf("unsafe request accepted: %d", out.Code)
				}
				return
			}
			if out.Code != 200 {
				t.Fatalf("import failed: %d %s", out.Code, out.Body.String())
			}
			var asset studio.Asset
			if err = json.Unmarshal(out.Body.Bytes(), &asset); err != nil || asset.ID == "" {
				t.Fatalf("asset response: %v", err)
			}
			req = httptest.NewRequest("GET", test.base+"/api/v1/assets/"+asset.ID+"/content", nil)
			req.Header.Set("Range", "bytes=0-7")
			out = httptest.NewRecorder()
			h.ServeHTTP(out, req)
			if out.Code != 206 || !bytes.Equal(out.Body.Bytes(), original.Bytes()[:8]) || out.Header().Get("Content-Type") != "image/png" {
				t.Fatalf("preview Range failure: %d %+v", out.Code, out.Header())
			}
			req = httptest.NewRequest("GET", test.base+"/api/v1/assets/"+asset.ID+"/content?download=1", nil)
			out = httptest.NewRecorder()
			h.ServeHTTP(out, req)
			if out.Code != 200 || !bytes.Equal(out.Body.Bytes(), original.Bytes()) || out.Header().Get("Content-Disposition") != "attachment; filename=synthetic.png" {
				t.Fatalf("download mismatch: %d %+v", out.Code, out.Header())
			}
		})
	}
}
