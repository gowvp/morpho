package seedance

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSeedanceCreate(t *testing.T) {
	var raw bytes.Buffer
	if e := png.Encode(&raw, image.NewGray(image.Rect(0, 0, 300, 300))); e != nil {
		t.Fatal(e)
	}
	off := false
	for _, tc := range []struct {
		op          Operation
		refs        []Reference
		ratio, omni string
		count       int
	}{
		{TextToVideo, nil, "9:16", "", 1},
		{ImageToVideo, []Reference{{Kind: "first_frame", Image: raw.Bytes()}, {Kind: "last_frame", URL: "https://example.invalid/last.jpg"}}, "adaptive", "", 3},
		{ReferenceToVideo, []Reference{{Kind: "reference_image", URL: "asset://image123"}, {Kind: "reference_video", URL: "https://example.invalid/ref.mp4"}, {Kind: "reference_audio", URL: "https://example.invalid/ref.mp3"}}, "9:16", "reference", 4},
	} {
		t.Run(string(tc.op), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/v3/contents/generations/tasks" || r.Header.Get("Authorization") != "Bearer test-only" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("wrong method/path/headers")
				}
				var got struct {
					Model   string
					Content []struct {
						Type, Role, Text string
						ImageURL         *struct{ URL string } `json:"image_url"`
						VideoURL         *struct{ URL string } `json:"video_url"`
						AudioURL         *struct{ URL string } `json:"audio_url"`
					}
					Duration          int
					Resolution, Ratio string
					Audio             *bool  `json:"generate_audio"`
					Omni              string `json:"omni_reference_task_type"`
				}
				if e := json.NewDecoder(r.Body).Decode(&got); e != nil {
					t.Error(e)
					return
				}
				if got.Model != "ep-test" || len(got.Content) != tc.count || got.Omni != tc.omni || got.Duration != 5 || got.Resolution != "720p" || got.Ratio != tc.ratio || got.Audio == nil || *got.Audio {
					t.Errorf("wrong body fields")
					return
				}
				if got.Content[0].Type != "text" || got.Content[0].Text != "场景" {
					t.Error("missing prompt")
				}
				for i, ref := range tc.refs {
					c := got.Content[i+1]
					if c.Role != ref.Kind {
						t.Errorf("wrong role %d", i)
					}
					switch {
					case len(ref.Image) > 0:
						if c.Type != "image_url" || c.ImageURL == nil || c.ImageURL.URL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(ref.Image) {
							t.Error("wrong image bytes")
						}
					case ref.Kind == "reference_video":
						if c.Type != "video_url" || c.VideoURL == nil || c.VideoURL.URL != ref.URL {
							t.Error("wrong video")
						}
					case ref.Kind == "reference_audio":
						if c.Type != "audio_url" || c.AudioURL == nil || c.AudioURL.URL != ref.URL {
							t.Error("wrong audio")
						}
					default:
						if c.Type != "image_url" || c.ImageURL == nil || c.ImageURL.URL != ref.URL {
							t.Error("wrong image URL")
						}
					}
				}
				fmt.Fprint(w, `{"id":"cgt-123"}`)
			}))
			defer srv.Close()
			c, e := New(srv.URL, srv.Client())
			if e != nil {
				t.Fatal(e)
			}
			task, e := c.Create(t.Context(), "test-only", Request{Model: "ep-test", Profile: "2.6", Operation: tc.op, Prompt: "场景", Duration: 5, Resolution: "720p", AspectRatio: tc.ratio, Audio: &off, References: tc.refs})
			if e != nil || task.State != "pending" || task.ID != "cgt-123" {
				t.Fatalf("task=%+v err=%v", task, e)
			}
		})
	}
}
func TestSeedancePoll(t *testing.T) {
	for _, tc := range []struct {
		s, state, u string
		err         bool
	}{
		{"queued", "pending", "", false}, {"running", "running", "", false}, {"succeeded", "succeeded", "https://example.invalid/a.mp4", false}, {"failed", "failed", "", false}, {"expired", "expired", "", false}, {"cancelled", "cancelled", "", false}, {"succeeded", "", "", true}, {"succeeded", "", "file:///private", true}, {"invalid", "", "", true},
	} {
		t.Run(tc.s+tc.u, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v3/contents/generations/tasks/cgt-123" || r.Header.Get("Authorization") != "Bearer test-only" {
					t.Error("wrong query")
				}
				fmt.Fprintf(w, `{"id":"cgt-123","status":%q,"content":{"video_url":%q},"error":{"message":"test-only"}}`, tc.s, tc.u)
			}))
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			task, e := c.Poll(t.Context(), "test-only", "cgt-123")
			if (e != nil) != tc.err || (!tc.err && (task.ID != "cgt-123" || task.State != tc.state)) {
				t.Fatalf("task=%+v err=%v", task, e)
			}
			if tc.state == "succeeded" && task.OutputURL != tc.u {
				t.Error("wrong result URL")
			}
			if strings.Contains(task.Error, "test-only") {
				t.Error("secret leaked")
			}
		})
	}
}
func TestSeedanceInputAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid input transmitted") }))
	defer srv.Close()
	c, _ := New(srv.URL, srv.Client())
	for _, req := range []Request{
		{Model: "ep-x", Profile: "2.0", Operation: TextToVideo, Prompt: "p", Duration: 16},
		{Model: "ep-x", Profile: "2.6", Operation: ImageToVideo, Prompt: "p", Duration: 5, AspectRatio: "9:16", References: []Reference{{Kind: "first_frame", URL: "https://example.invalid/f.png"}}},
		{Model: "ep-x", Profile: "2.0", Operation: ReferenceToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "reference_audio", URL: "https://example.invalid/a.mp3"}}},
		{Model: "ep-x", Profile: "2.5-flash", Operation: TextToVideo, Prompt: "p", Duration: 5, Resolution: "1080p"},
		{Model: "ep-x", Operation: ReferenceToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", URL: "https://example.invalid/a.jpg"}}},
		{Model: "ep-x", Operation: ReferenceToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "reference_video", URL: "file:///private"}}},
	} {
		if _, e := c.Create(t.Context(), "test-only", req); e == nil {
			t.Errorf("accepted invalid %+v", req)
		}
	}
	for _, tc := range []struct {
		code int
		body string
	}{
		{429, `{"error":{"message":"test-secret"}}`}, {200, `{"id":"other","status":"queued"}`}, {200, `{"error":{"message":"test-secret"}}`},
	} {
		t.Run(fmt.Sprint(tc.code)+tc.body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code); fmt.Fprint(w, tc.body) }))
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			_, e := c.Poll(t.Context(), "test-secret", "cgt-123")
			if e == nil || strings.Contains(e.Error(), "test-secret") {
				t.Fatalf("bad failure:%v", e)
			}
		})
	}
}

func TestOfficialVersionedModelNameCapability(t *testing.T) {
	// Official examples use hyphenated model names, not the marketing 2.5 label.
	r := Request{Model: "doubao-seedance-2-5-260628", Operation: ReferenceToVideo, Prompt: "p", Duration: 20, Resolution: "1080p", References: []Reference{{Kind: "reference_video", URL: "https://example.invalid/clip.mp4"}}}
	b, e := makeBody(r)
	if e != nil || b.OmniType != "reference" {
		t.Fatalf("official named model capability not inferred: %v", e)
	}
}
