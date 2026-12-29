package studioapi_test

import (
	"bytes"
	"github.com/ixugo/aigc-studio/internal/bootstrap"
	"github.com/ixugo/aigc-studio/internal/web/studioapi"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestActualAPIRejectsMultipleFilesAndDuplicateJSON(t *testing.T) {
	c, close, e := bootstrap.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer close()
	s := httptest.NewServer(studioapi.New(c))
	defer s.Close()
	png, e := os.ReadFile("../../provider/fixtures/demo.png")
	if e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for _, n := range []string{"one.png", "two.png"} {
		part, _ := m.CreateFormFile("file", n)
		part.Write(png)
	}
	m.Close()
	req, _ := http.NewRequest("POST", s.URL+"/api/v1/assets", &b)
	req.Header.Set("X-AIGC-Studio", "1")
	req.Header.Set("Content-Type", m.FormDataContentType())
	res, e := s.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatal("multiple uploads accepted", res.StatusCode)
	}
	assets, e := c.ListAssets(t.Context())
	if e != nil || len(assets) != 0 {
		t.Fatal("partial file persisted", assets, e)
	}
	req, _ = http.NewRequest("POST", s.URL+"/api/v1/jobs", bytes.NewBufferString(`{"providerId":"demo","providerId":"demo","request":{"operation":"text_to_video","prompt":"fixture"}}`))
	req.Header.Set("X-AIGC-Studio", "1")
	req.Header.Set("Content-Type", "application/json")
	res, e = s.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatal("duplicate JSON accepted")
	}
	jobs, e := c.ListJobs(t.Context())
	if e != nil || len(jobs) != 0 {
		t.Fatal("job was scheduled")
	}
}
func TestLocalProviderSettingsRedactKeyAndInstanceLock(t *testing.T) {
	dir := t.TempDir()
	c, close, e := bootstrap.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer close()
	if _, release, e := bootstrap.Open(dir); e == nil {
		release()
		t.Fatal("same database opened twice")
	}
	s := httptest.NewServer(studioapi.New(c))
	defer s.Close()
	req, _ := http.NewRequest("POST", s.URL+"/api/v1/providers", bytes.NewBufferString(`{"name":"fixture","kind":"openai_images","baseUrl":"https://api.openai.com/v1","model":"gpt-image-2.6-flare","apiKey":"FIXTURE_SECRET_123","saveKey":false,"enabled":true}`))
	req.Header.Set("X-AIGC-Studio", "1")
	req.Header.Set("Content-Type", "application/json")
	res, e := s.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || bytes.Contains(b, []byte("FIXTURE_SECRET_123")) {
		t.Fatal("credential response unsound", res.StatusCode)
	}
	res, e = s.Client().Get(s.URL + "/api/v1/providers")
	if e != nil {
		t.Fatal(e)
	}
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if bytes.Contains(b, []byte("FIXTURE_SECRET_123")) {
		t.Fatal("credential disclosed")
	}
}
