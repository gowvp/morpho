package kling

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreate(t *testing.T) {
	for _, tc := range []struct {
		op       Operation
		refs     []Reference
		wantKind string
	}{
		{TextToVideo, nil, ""},
		{ImageToVideo, []Reference{{Kind: "first_frame", URL: "https://example.invalid/image.jpg"}}, "first_frame"},
		{OmniVideo, []Reference{{Kind: "refer_image", ID: "r1", URL: "https://example.invalid/image.png"}, {Kind: "feature_video", ID: "v1", URL: "https://example.invalid/video.mp4"}}, "refer_image"},
	} {
		t.Run(string(tc.op), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/"+string(tc.op)+"/kling-4.0" || r.Header.Get("Authorization") != "Bearer mock-only" || r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("wrong method/path/headers: %s %s", r.Method, r.URL.Path)
				}
				var got struct {
					Contents []struct{ Type, Text, URL, ID string }
					Settings struct {
						Duration    int
						Resolution  string
						AspectRatio string `json:"aspect_ratio"`
					}
					Options struct {
						ExternalID string `json:"external_task_id"`
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				if len(got.Contents) != 1+len(tc.refs) || got.Contents[0].Type != "prompt" || got.Contents[0].Text != "山风" || got.Settings.Duration != 5 || got.Settings.Resolution != "720p" || got.Settings.AspectRatio != "9:16" || got.Options.ExternalID != "my-job" {
					t.Errorf("incorrect request: %+v", got)
				}
				if tc.wantKind != "" && (got.Contents[1].Type != tc.wantKind || got.Contents[1].URL != tc.refs[0].URL) {
					t.Errorf("incorrect ref: %+v", got)
				}
				fmt.Fprint(w, `{"code":0,"data":{"id":"task-1","status":"submitted"}}`)
			}))
			defer srv.Close()
			c, e := New(srv.URL, srv.Client())
			if e != nil {
				t.Fatal(e)
			}
			task, e := c.Create(t.Context(), "mock-only", Request{Operation: tc.op, Prompt: "山风", Duration: 5, Resolution: "720p", AspectRatio: "9:16", ExternalTaskID: "my-job", References: tc.refs})
			if e != nil || task.ID != "task-1" || task.State != "pending" {
				t.Fatalf("task=%+v err=%v", task, e)
			}
		})
	}
}
func TestPollingStates(t *testing.T) {
	for _, tc := range []struct {
		status, state, outputs string
		wantErr                bool
	}{
		{"submitted", "pending", "", false}, {"processing", "running", "", false}, {"succeeded", "succeeded", `,"outputs":[{"type":"image","url":"https://example.invalid/a.jpg"},{"type":"video","url":"https://example.invalid/out.mp4"}]`, false},
		{"failed", "failed", "", false}, {"succeeded", "", "", true}, {"succeeded", "", `,"outputs":[{"type":"video","url":"file:///etc/passwd"}]`, true}, {"unexpected", "", "", true},
	} {
		t.Run(tc.status+tc.outputs, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/tasks" || r.URL.Query().Get("task_ids") != "wanted" || r.Header.Get("Authorization") != "Bearer mock-only" {
					t.Errorf("wrong query %s %s", r.Method, r.URL)
				}
				b, _ := io.ReadAll(r.Body)
				if len(b) != 0 {
					t.Error("GET had body")
				}
				fmt.Fprintf(w, `{"code":0,"data":[{"id":"other","status":"failed"},{"id":"wanted","status":"%s"%s}]}`, tc.status, tc.outputs)
			}))
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			task, e := c.Poll(t.Context(), "mock-only", "wanted", OmniVideo)
			if (e != nil) != tc.wantErr || (!tc.wantErr && (task.State != tc.state || task.ID != "wanted")) {
				t.Fatalf("task=%+v err=%v", task, e)
			}
			if tc.state == "succeeded" && task.OutputURL != "https://example.invalid/out.mp4" {
				t.Fatal("wrong video output")
			}
			if tc.state == "failed" && task.Error == "" {
				t.Fatal("missing safe failure")
			}
		})
	}
}
func TestSafeFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{401, `{"message":"mock-secret"}`}, {429, `{"message":"mock-secret"}`}, {200, `{"code":123,"message":"mock-secret"}`}, {200, `{"code":0,"data":[]}`}, {200, `{"broken":"mock-secret"`},
	} {
		t.Run(fmt.Sprint(tc.status)+tc.body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) }))
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			_, e := c.Poll(t.Context(), "mock-secret", "task-1", TextToVideo)
			if e == nil || strings.Contains(e.Error(), "mock-secret") {
				t.Fatalf("invalid/redaction error: %v", e)
			}
		})
	}
}
func TestRejectBadReferences(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid request transmitted") }))
	defer srv.Close()
	c, _ := New(srv.URL, srv.Client())
	for _, req := range []Request{
		{Operation: TextToVideo, Prompt: "p", Duration: 2},
		{Operation: TextToVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "first_frame", URL: "https://example.invalid/a.png"}}},
		{Operation: ImageToVideo, Prompt: "p", Duration: 5},
		{Operation: OmniVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "feature_video", URL: "file:///secret"}}},
		{Operation: OmniVideo, Prompt: "p", Duration: 5, References: []Reference{{Kind: "refer_image", URL: "https://example.invalid/a.png", Image: []byte("not image")}}},
	} {
		if _, e := c.Create(t.Context(), "mock-only", req); e == nil {
			t.Errorf("accepted %+v", req)
		}
	}
}

func TestImageBytesAndNoRedirect(t *testing.T) {
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 300, 300))); err != nil {
		t.Fatal(err)
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body createBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if len(body.Contents) != 2 || body.Contents[1].URL != base64.StdEncoding.EncodeToString(raw.Bytes()) {
			t.Error("not official raw base64 input")
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, srv.Client())
	_, err := c.Create(t.Context(), "mock-only", Request{Operation: ImageToVideo, Prompt: "movement", Duration: 5, References: []Reference{{Kind: "first_frame", Image: raw.Bytes()}}})
	if err == nil || !strings.Contains(err.Error(), "307") {
		t.Fatalf("expected redirect rejection: %v", err)
	}
}
