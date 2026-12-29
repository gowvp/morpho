package provider

import (
	"context"
	_ "embed"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"io"
	"strings"
	"uuid"
)

//go:embed fixtures/demo.mp4
var demoVideo []byte

//go:embed fixtures/demo.png
var demoImage []byte

type Demo struct{}

func (Demo) Operations() []studio.Operation {
	return []studio.Operation{studio.TextToVideo, studio.ImageToVideo, studio.ReferenceToVideo, studio.ImageGenerate, studio.ImageEdit, studio.FaceSwap}
}
func (Demo) RequiresKey() bool                       { return false }
func (Demo) DefaultBaseURL() string                  { return "" }
func (Demo) Validate(r studio.ProviderRequest) error { return nil }
func (Demo) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	return studio.Task{ID: "demo-" + uuid.New().String(), Status: "running", Progress: 20}, ctx.Err()
}
func (Demo) Poll(ctx context.Context, p studio.Provider, key, id string, op studio.Operation) (studio.Task, error) {
	if !strings.HasPrefix(id, "demo-") {
		return studio.Task{}, errors.New("非法演示任务")
	}
	media := demoVideo
	mime := "video/mp4"
	if op == studio.ImageGenerate || op == studio.ImageEdit || op == studio.FaceSwap {
		media = demoImage
		mime = "image/png"
	}
	return studio.Task{ID: id, Status: "succeeded", Progress: 100, Bytes: media, MIME: mime}, ctx.Err()
}
func (Demo) Download(context.Context, studio.Provider, string, string) (io.ReadCloser, error) {
	return nil, errors.New("演示无需下载")
}
