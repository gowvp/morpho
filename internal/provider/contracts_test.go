package provider

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOfficialOpenAIImageSDKGenerateEditAndNoRetry(t *testing.T) {
	png, e := os.ReadFile("fixtures/demo.png")
	if e != nil {
		t.Fatal(e)
	}
	var requests atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("authorization not sent")
		}
		if fail.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/v1/images/generations":
			var in map[string]any
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in["model"] != "gpt-image-2.6-flare" || in["prompt"] != "fixture" || in["size"] != "1536x1024" {
				t.Error("wrong real SDK json", e)
			}
		case "/v1/images/edits":
			if e := r.ParseMultipartForm(5 << 20); e != nil {
				t.Error(e)
				w.WriteHeader(400)
				return
			}
			defer r.MultipartForm.RemoveAll()
			if len(r.MultipartForm.File["image[]"]) != 2 && len(r.MultipartForm.File["image"]) != 2 {
				t.Error("expected two actual file parts", r.MultipartForm.File)
			}
			if !strings.Contains(r.FormValue("prompt"), "first authorized image") {
				t.Error("missing reference edit instruction")
			}
		default:
			t.Error("unknown SDK path", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"created": 1, "data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString(png)}}})
	}))
	defer srv.Close()
	sdk := Images{HTTP: srv.Client()}
	p := studio.Provider{BaseURL: srv.URL + "/v1", Model: "gpt-image-2.6-flare"}
	req := studio.ProviderRequest{Model: p.Model, Request: studio.Request{Operation: studio.ImageGenerate, Prompt: "fixture", Ratio: "16:9"}}
	task, e := sdk.Submit(t.Context(), p, "synthetic", req)
	if e != nil || !bytes.Equal(task.Bytes, png) {
		t.Fatal(e)
	}
	req.Request.Operation = studio.FaceSwap
	req.Media = []studio.MediaInput{{Role: "source_face", MIME: "image/png", Bytes: png}, {Role: "target_face", MIME: "image/png", Bytes: png}}
	task, e = sdk.Submit(t.Context(), p, "synthetic", req)
	if e != nil || !bytes.Equal(task.Bytes, png) {
		t.Fatal(e)
	}
	fail.Store(true)
	_, e = sdk.Submit(t.Context(), p, "synthetic", req)
	if e == nil || requests.Load() != 3 {
		t.Fatal("SDK retries chargeable POST", requests.Load(), e)
	}
}
func TestCompatibleVideoActualMultipartPollContent(t *testing.T) {
	var posts atomic.Int32
	media, e := os.ReadFile("fixtures/demo.mp4")
	if e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("missing bearer")
		}
		switch r.URL.Path {
		case "/v1/videos":
			posts.Add(1)
			if e := r.ParseMultipartForm(1 << 20); e != nil {
				t.Error(e)
			}
			if r.FormValue("model") != "custom-v" || r.FormValue("seconds") != "4" || r.FormValue("size") != "1280x720" {
				t.Error("invalid multipart")
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"v_1","status":"queued"}`)
		case "/v1/videos/v_1":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"id":"v_1","status":"completed","progress":100}`)
		case "/v1/videos/v_1/content":
			w.Write(media)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	a := CompatibleVideo{HTTP: srv.Client()}
	p := studio.Provider{Model: "custom-v", BaseURL: srv.URL + "/v1"}
	if e = a.ValidateProvider(studio.Provider{BaseURL: "https://api.openai.com/v1"}); e == nil {
		t.Fatal("retired official endpoint allowed")
	}
	task, e := a.Submit(t.Context(), p, "synthetic", studio.ProviderRequest{Model: p.Model, Request: studio.Request{Operation: studio.TextToVideo, Duration: 4, Ratio: "16:9", Resolution: "720p", Prompt: "fixture"}})
	if e != nil || task.ID != "v_1" || task.Status != "running" {
		t.Fatal(task, e)
	}
	task, e = a.Poll(t.Context(), p, "synthetic", task.ID, studio.TextToVideo)
	if e != nil || task.Status != "succeeded" {
		t.Fatal(task, e)
	}
	r, e := a.Download(t.Context(), p, "synthetic", task.URL)
	if e != nil {
		t.Fatal(e)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if !bytes.Equal(got, media) || posts.Load() != 1 {
		t.Fatal("incorrect download/repeat submit")
	}
	if _, e = a.Download(t.Context(), p, "synthetic", "https://other.invalid/v1/videos/v_1/content"); e == nil {
		t.Fatal("authorization sent out of configured origin")
	}
}
func TestDownloadNetworkAddressBoundaries(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.0.0.5", "169.254.169.254", "100.64.0.1", "::1", "::ffff:127.0.0.1", "fd00::1", "64:ff9b::a00:1"} {
		if publicIP(netip.MustParseAddr(s)) {
			t.Errorf("accepted prohibited host %s", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !publicIP(netip.MustParseAddr(s)) {
			t.Error("public unexpectedly rejected")
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("local server reached") }))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL, nil)
	if _, e := NewHTTP().Do(req); e == nil {
		t.Fatal("production transport reached local server")
	}
}
