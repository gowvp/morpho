package wan

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWanCreate(t *testing.T) {
	var jpg bytes.Buffer
	if e := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 300, 300)), nil); e != nil {
		t.Fatal(e)
	}
	off := false
	for _, tc := range []struct {
		op       Operation
		refs     []Reference
		expected []string
	}{
		{TextToVideo, nil, nil},
		{ImageToVideo, []Reference{{Kind: "first_frame", Image: jpg.Bytes()}, {Kind: "last_frame", URL: "https://example.invalid/last.jpg"}}, []string{"data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg.Bytes()), "https://example.invalid/last.jpg"}},
		{ReferenceToVideo, []Reference{{Kind: "reference_image", URL: "https://example.invalid/ref.jpg"}, {Kind: "reference_video", URL: "oss://dashscope-instant/demo.mp4", DurationSeconds: 7}}, []string{"https://example.invalid/ref.jpg", "oss://dashscope-instant/demo.mp4"}},
	} {
		t.Run(string(tc.op), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/v1/services/aigc/video-generation/video-synthesis" || r.Header.Get("Authorization") != "Bearer mock-only" || r.Header.Get("X-DashScope-Async") != "enable" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("wrong request: %s %s", r.Method, r.URL.Path)
				}
				var got struct {
					Model string
					Input struct {
						Prompt string
						Media  []struct{ Type, URL string }
					}
					Parameters struct {
						Duration          int
						Resolution, Ratio string
						Audio             *bool
					}
				}
				if e := json.NewDecoder(r.Body).Decode(&got); e != nil {
					t.Error(e)
					return
				}
				if got.Model != "wan3.0-video-prime" || got.Input.Prompt != "测试" || got.Parameters.Duration != 5 || got.Parameters.Resolution != "720P" || got.Parameters.Ratio != "9:16" || got.Parameters.Audio == nil || *got.Parameters.Audio {
					t.Errorf("wrong task payload: model/settings/prompt")
				}
				if len(got.Input.Media) != len(tc.refs) {
					t.Errorf("wrong media count")
					return
				}
				for i, m := range got.Input.Media {
					if m.Type != tc.refs[i].Kind || m.URL != tc.expected[i] {
						t.Errorf("wrong media %d", i)
					}
				}
				fmt.Fprint(w, `{"output":{"task_id":"v1","task_status":"PENDING"},"request_id":"rid"}`)
			}))
			defer srv.Close()
			c, e := New(srv.URL, srv.Client())
			if e != nil {
				t.Fatal(e)
			}
			task, e := c.Create(t.Context(), "mock-only", Request{Model: "wan3.0-video-prime", Operation: tc.op, Prompt: "测试", Duration: 5, Resolution: "720p", AspectRatio: "9:16", Audio: &off, References: tc.refs})
			if e != nil || task.ID != "v1" || task.State != "pending" {
				t.Fatalf("task=%+v error=%v", task, e)
			}
		})
	}
}
func TestWanPoll(t *testing.T) {
	for _, tc := range []struct {
		status, state, url string
		wantErr            bool
	}{
		{"PENDING", "pending", "", false}, {"RUNNING", "running", "", false}, {"SUCCEEDED", "succeeded", "https://example.invalid/movie.mp4", false},
		{"FAILED", "failed", "", false}, {"CANCELED", "cancelled", "", false}, {"UNKNOWN", "unknown", "", false}, {"SUCCEEDED", "", "", true}, {"SUCCEEDED", "", "file:///private/file", true}, {"INVALID", "", "", true},
	} {
		t.Run(tc.status+tc.url, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v1/tasks/task-1" || r.Header.Get("Authorization") != "Bearer mock-only" {
					t.Errorf("wrong query %s %s", r.Method, r.URL)
				}
				fmt.Fprintf(w, `{"output":{"task_id":"task-1","task_status":%q,"video_url":%q,"message":"mock-only"}}`, tc.status, tc.url)
			}))
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			task, e := c.Poll(t.Context(), "mock-only", "task-1")
			if (e != nil) != tc.wantErr || (!tc.wantErr && (task.ID != "task-1" || task.State != tc.state)) {
				t.Fatalf("task=%+v err=%v", task, e)
			}
			if tc.state == "succeeded" && task.OutputURL != tc.url {
				t.Fatal("wrong result URL")
			}
			if strings.Contains(task.Error, "mock-only") {
				t.Fatal("provider message leaked")
			}
		})
	}
}
func TestWanFailuresBeforeOrDuringHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid request transmitted") }))
	defer srv.Close()
	c, _ := New(srv.URL, srv.Client())
	for _, r := range []Request{
		{Operation: TextToVideo, Prompt: "p", Duration: 1},
		{Operation: ImageToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", URL: "https://example.invalid/a.jpg"}, {Kind: "reference_video", URL: "https://example.invalid/b.mp4"}}},
		{Operation: ReferenceToVideo, Prompt: "p", Duration: 28, References: []Reference{{Kind: "reference_video", URL: "https://example.invalid/b.mp4", DurationSeconds: 5}}},
		{Operation: ReferenceToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "reference_video", URL: "file:///private/movie.mp4"}}},
		{Operation: ImageToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "last_frame", URL: "https://example.invalid/a.jpg"}}},
	} {
		if _, e := c.Create(t.Context(), "mock-only", r); e == nil {
			t.Error("invalid accepted")
		}
	}
	for _, tc := range []struct {
		status int
		body   string
	}{
		{429, `{"message":"mock-secret"}`}, {200, `{"code":"InvalidApiKey","message":"mock-secret"}`}, {200, `{"output":{"task_id":"other","task_status":"PENDING"}}`},
	} {
		t.Run(fmt.Sprint(tc.status)+tc.body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) }))
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			_, e := c.Poll(t.Context(), "mock-secret", "task-1")
			if e == nil || strings.Contains(e.Error(), "mock-secret") {
				t.Fatalf("bad error: %v", e)
			}
		})
	}
}

func TestOpaquePNG(t *testing.T) {
	var opaque, alpha bytes.Buffer
	if e := png.Encode(&opaque, image.NewGray(image.Rect(0, 0, 300, 300))); e != nil {
		t.Fatal(e)
	}
	if e := png.Encode(&alpha, image.NewNRGBA(image.Rect(0, 0, 300, 300))); e != nil {
		t.Fatal(e)
	}
	r := Request{Operation: ImageToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", Image: opaque.Bytes()}}}
	b, e := makeBody(r)
	if e != nil || !strings.HasPrefix(b.Input.Media[0].URL, "data:image/png;base64,") {
		t.Fatalf("opaque PNG rejected: %v", e)
	}
	r.References[0].Image = alpha.Bytes()
	if _, e = makeBody(r); e == nil {
		t.Fatal("alpha PNG accepted")
	}
}
