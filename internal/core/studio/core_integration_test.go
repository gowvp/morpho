package studio_test

import (
	"bytes"
	"context"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/core/studio/stores/studiodb"
	"github.com/ixugo/aigc-studio/internal/credential"
	"github.com/ixugo/aigc-studio/internal/media"
	"github.com/ixugo/aigc-studio/internal/provider"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type rig struct {
	core  *studio.Core
	db    studiodb.DB
	dir   string
	close func()
}

func openRig(t *testing.T, dir string, adapters map[string]studio.Adapter) *rig {
	t.Helper()
	db, closeDB, e := studiodb.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	blobs, closeBlob, e := media.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	keys := credential.New(nil)
	c := studio.New(db, blobs, keys, adapters)
	if e = c.SeedProviders(t.Context()); e != nil {
		t.Fatal(e)
	}
	return &rig{c, db, dir, func() { closeBlob(); closeDB() }}
}
func newJob(t *testing.T, r *rig, providerID string, op studio.Operation, refs ...studio.MediaRef) studio.Job {
	t.Helper()
	j, e := r.core.CreateJob(t.Context(), studio.CreateJobInput{ProviderID: providerID, Request: studio.Request{Operation: op, Prompt: "synthetic", Media: refs, Duration: 5, Ratio: "16:9", Resolution: "720p"}, ConfirmCharge: true, AuthorizedMedia: true, AuthorizedFaces: true})
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func get(t *testing.T, r *rig, id string) studio.Job {
	t.Helper()
	j, e := r.core.GetJob(t.Context(), id)
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func due(t *testing.T, r *rig, id string) {
	t.Helper()
	j := get(t, r, id)
	rev := j.Revision
	j.Revision++
	j.NextCheckAt = time.Now().Add(-time.Second)
	if e := r.db.UpdateJob(t.Context(), j, rev); e != nil {
		t.Fatal(e)
	}
}
func step(t *testing.T, r *rig) {
	t.Helper()
	if e := r.core.Step(t.Context()); e != nil {
		t.Fatal(e)
	}
}
func fixture(t *testing.T, ext string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join("..", "..", "provider", "fixtures", "demo."+ext))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestDemoDurableImportGenerateAndResume(t *testing.T) {
	dir := t.TempDir()
	adapt := map[string]studio.Adapter{"mock": provider.Demo{}}
	r := openRig(t, dir, adapt)
	image := fixture(t, "png")
	a, e := r.core.Import(t.Context(), "../safe.png", bytes.NewReader(image))
	if e != nil {
		t.Fatal(e)
	}
	if a.Name != "safe.png" || a.Bytes != int64(len(image)) {
		t.Fatal(a)
	}
	j := newJob(t, r, "demo", studio.ImageToVideo, studio.MediaRef{AssetID: a.ID, Role: "first_frame"})
	step(t, r)
	j = get(t, r, j.ID)
	if j.State != studio.Running || j.ExternalID == "" {
		t.Fatal(j)
	}
	origID := j.ExternalID
	r.close()
	r = openRig(t, dir, adapt)
	defer r.close()
	due(t, r, j.ID)
	step(t, r)
	j = get(t, r, j.ID)
	if j.State != studio.Succeeded || j.ExternalID != origID || !j.Mock || j.ResultAssetID == "" {
		t.Fatal(j)
	}
	a, f, e := r.core.OpenAsset(t.Context(), j.ResultAssetID)
	if e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(f)
	f.Close()
	if e != nil || !bytes.Equal(b, fixture(t, "mp4")) || !a.Mock || !a.Generated {
		t.Fatal("incorrect output")
	}
}

type fakeAdapter struct {
	mu                        sync.Mutex
	submits, polls, downloads int
	submitErr                 error
	submitTask, pollTask      studio.Task
	downloadErr               error
	image                     []byte
}

func (*fakeAdapter) Operations() []studio.Operation {
	return []studio.Operation{studio.TextToVideo, studio.FaceSwap}
}
func (*fakeAdapter) RequiresKey() bool                     { return true }
func (*fakeAdapter) DefaultBaseURL() string                { return "https://fixture.invalid" }
func (*fakeAdapter) Validate(studio.ProviderRequest) error { return nil }
func (f *fakeAdapter) Submit(context.Context, studio.Provider, string, studio.ProviderRequest) (studio.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submits++
	return f.submitTask, f.submitErr
}
func (f *fakeAdapter) Poll(context.Context, studio.Provider, string, string, studio.Operation) (studio.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	return f.pollTask, nil
}
func (f *fakeAdapter) Download(context.Context, studio.Provider, string, string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads++
	if f.downloadErr != nil {
		return nil, f.downloadErr
	}
	return io.NopCloser(bytes.NewReader(f.image)), nil
}
func saveTestProvider(t *testing.T, r *rig) studio.ProviderView {
	t.Helper()
	v, e := r.core.SaveProvider(t.Context(), studio.ProviderInput{Name: "fixture", Kind: "fake", Model: "model", Enabled: true, APIKey: "synthetic-key"})
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func TestSubmissionAmbiguityNeverAutoChargesAgain(t *testing.T) {
	f := &fakeAdapter{submitErr: errors.New("network interrupted")}
	r := openRig(t, t.TempDir(), map[string]studio.Adapter{"mock": provider.Demo{}, "fake": f})
	defer r.close()
	p := saveTestProvider(t, r)
	if _, e := r.core.CreateJob(t.Context(), studio.CreateJobInput{ProviderID: p.ID, Request: studio.Request{Operation: studio.TextToVideo, Prompt: "x"}}); e == nil {
		t.Fatal("charge gate accepted")
	}
	j := newJob(t, r, p.ID, studio.TextToVideo)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if e := r.core.Step(t.Context()); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	j = get(t, r, j.ID)
	if j.State != studio.Unknown || f.submits != 1 {
		t.Fatalf("state %s submits %d", j.State, f.submits)
	}
	if _, e := r.core.RetryJob(t.Context(), j.ID, studio.RetryInput{ConfirmCharge: true}); e == nil {
		t.Fatal("unknown retry without confirmation")
	}
	if _, e := r.core.ResumeJob(t.Context(), j.ID); e == nil {
		t.Fatal("unknown submission cannot resume")
	}
	for range 3 {
		step(t, r)
	}
	if f.submits != 1 {
		t.Fatal("duplicate charge")
	}
}
func TestDownloadRetryPollsOriginalNeverResubmits(t *testing.T) {
	f := &fakeAdapter{submitTask: studio.Task{ID: "same", Status: "running"}, pollTask: studio.Task{ID: "same", Status: "succeeded", URL: "https://media.invalid/initial"}, downloadErr: errors.New("expired"), image: fixture(t, "mp4")}
	r := openRig(t, t.TempDir(), map[string]studio.Adapter{"mock": provider.Demo{}, "fake": f})
	defer r.close()
	p := saveTestProvider(t, r)
	j := newJob(t, r, p.ID, studio.TextToVideo)
	step(t, r)
	due(t, r, j.ID)
	step(t, r)
	j = get(t, r, j.ID)
	if j.State != studio.DownloadFailed || f.submits != 1 || f.downloads != 1 {
		t.Fatal(j)
	}
	f.downloadErr = nil
	f.pollTask.URL = "https://media.invalid/refreshed"
	if _, e := r.core.ResumeJob(t.Context(), j.ID); e != nil {
		t.Fatal(e)
	}
	step(t, r)
	j = get(t, r, j.ID)
	if j.State != studio.Succeeded || f.submits != 1 || f.polls != 2 || f.downloads != 2 || j.ExternalID != "same" {
		t.Fatalf("%+v %d %d %d", j, f.submits, f.polls, f.downloads)
	}
}
func TestRestartSubmittingIsUnknownAndAssetIntegrity(t *testing.T) {
	r := openRig(t, t.TempDir(), map[string]studio.Adapter{"mock": provider.Demo{}})
	defer r.close()
	j := newJob(t, r, "demo", studio.TextToVideo)
	rev := j.Revision
	j.Revision++
	j.State = studio.Submitting
	if e := r.db.UpdateJob(t.Context(), j, rev); e != nil {
		t.Fatal(e)
	}
	if e := r.db.RecoverSubmissions(t.Context()); e != nil {
		t.Fatal(e)
	}
	if get(t, r, j.ID).State != studio.Unknown {
		t.Fatal("restart silently resubmits")
	}
	image := fixture(t, "png")
	asset, e := r.core.Import(t.Context(), "asset.png", bytes.NewReader(image))
	if e != nil {
		t.Fatal(e)
	}
	image[len(image)-1] ^= 1
	if e = os.WriteFile(filepath.Join(r.dir, "media", asset.StorageKey), image, 0600); e != nil {
		t.Fatal(e)
	}
	j = newJob(t, r, "demo", studio.ImageToVideo, studio.MediaRef{AssetID: asset.ID, Role: "first_frame"})
	step(t, r)
	if get(t, r, j.ID).State != studio.Failed {
		t.Fatal("same size changed asset was transmitted")
	}
}
func TestRejectMissingFaceConsentAndWrongTypeOutput(t *testing.T) {
	f := &fakeAdapter{submitTask: studio.Task{ID: "id", Status: "succeeded", Bytes: fixture(t, "png")}}
	r := openRig(t, t.TempDir(), map[string]studio.Adapter{"mock": provider.Demo{}, "fake": f})
	defer r.close()
	p := saveTestProvider(t, r)
	if _, e := r.core.CreateJob(t.Context(), studio.CreateJobInput{ProviderID: p.ID, ConfirmCharge: true, Request: studio.Request{Operation: studio.FaceSwap, Prompt: "x"}}); e == nil {
		t.Fatal("face consent gate bypass")
	}
	j := newJob(t, r, p.ID, studio.TextToVideo)
	step(t, r)
	if get(t, r, j.ID).State == studio.Succeeded {
		t.Fatal("image mislabelled video")
	}
}

func TestKlingActualInputPreflightFailsWithoutSubmission(t *testing.T) {
	r := openRig(t, t.TempDir(), map[string]studio.Adapter{"mock": provider.Demo{}, "kling": provider.Kling{HTTP: provider.NewHTTP()}})
	defer r.close()
	p, e := r.core.SaveProvider(t.Context(), studio.ProviderInput{Name: "Kling fixture", Kind: "kling", BaseURL: "https://fixture.invalid", Model: "kling-4.0", APIKey: "synthetic", Enabled: true})
	if e != nil {
		t.Fatal(e)
	}
	// Accurate PNG dimensions 480x270; Kling requires both sides >=300 pixels.
	a, e := r.core.Import(t.Context(), "too-short.png", bytes.NewReader(fixture(t, "png")))
	if e != nil {
		t.Fatal(e)
	}
	j := newJob(t, r, p.ID, studio.ImageToVideo, studio.MediaRef{Role: "first_frame", AssetID: a.ID})
	step(t, r)
	j = get(t, r, j.ID)
	if j.State != studio.Failed || j.ExternalID != "" || j.Error != "请求参数不合法" {
		t.Fatalf("expected local preflight failure, not unknown submission: %+v", j)
	}
}
func TestProviderExpiredIsUnknownAndRequiresExplicitNewCharge(t *testing.T) {
	f := &fakeAdapter{submitTask: studio.Task{ID: "known", Status: "running"}, pollTask: studio.Task{ID: "known", Status: "unknown"}}
	r := openRig(t, t.TempDir(), map[string]studio.Adapter{"mock": provider.Demo{}, "fake": f})
	defer r.close()
	p := saveTestProvider(t, r)
	j := newJob(t, r, p.ID, studio.TextToVideo)
	step(t, r)
	due(t, r, j.ID)
	step(t, r)
	j = get(t, r, j.ID)
	if j.State != studio.Unknown || j.ExternalID != "known" || f.submits != 1 {
		t.Fatal(j)
	}
	if _, e := r.core.RetryJob(t.Context(), j.ID, studio.RetryInput{ConfirmCharge: true}); e == nil {
		t.Fatal("unknown status must also confirm prior charge")
	}
}
