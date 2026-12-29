package provider

import (
	"context"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/provider/kling"
	"io"
	"net/http"
	"slices"
)

type Kling struct{ HTTP *http.Client }

func (Kling) Operations() []studio.Operation {
	return []studio.Operation{studio.TextToVideo, studio.ImageToVideo, studio.ReferenceToVideo}
}
func (Kling) RequiresKey() bool      { return true }
func (Kling) DefaultBaseURL() string { return kling.DefaultBaseURL }
func (Kling) Validate(r studio.ProviderRequest) error {
	if r.Model != "kling-4.0" {
		return errors.New("当前接口固定支持 kling-4.0")
	}
	if r.Request.Duration < 3 || r.Request.Duration > 30 {
		return errors.New("可灵时长须为3–30秒")
	}
	if !slices.Contains([]string{"720p", "1080p"}, r.Request.Resolution) {
		return errors.New("可灵分辨率须为720p或1080p")
	}
	if r.Request.Operation == studio.ImageToVideo && (len(r.Media) != 1 || r.Media[0].Role != "first_frame") {
		return errors.New("图生视频请选择一张首帧图片")
	}
	for _, m := range r.Media {
		if r.Request.Operation == studio.ReferenceToVideo && !slices.Contains([]string{"reference_image", "reference_video"}, m.Role) {
			return errors.New("参考视频仅支持参考图片/视频")
		}
		if m.Role == "reference_video" && m.URL == "" {
			return errors.New("参考视频须为已授权HTTPS URL")
		}
		if m.URL == "" && !slices.Contains([]string{"image/png", "image/jpeg"}, m.MIME) {
			return errors.New("上传图片须为PNG或JPEG")
		}
	}
	// Metadata-only checks run at enqueue; bytes are checked before the durable submitting transition.
	for _, m := range r.Media {
		if m.URL == "" && len(m.Bytes) == 0 {
			return nil
		}
	}
	return kling.ValidateRequest(klingRequest(r))
}
func klingOp(op studio.Operation) kling.Operation {
	switch op {
	case studio.TextToVideo:
		return kling.TextToVideo
	case studio.ImageToVideo:
		return kling.ImageToVideo
	default:
		return kling.OmniVideo
	}
}
func (a Kling) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	if e := a.Validate(r); e != nil {
		return studio.Task{}, &studio.SubmitError{Message: e.Error(), Definite: true}
	}
	c, e := kling.New(p.BaseURL, a.HTTP)
	if e != nil {
		return studio.Task{}, &studio.SubmitError{Message: "可灵配置无效", Definite: true}
	}
	req := klingRequest(r)
	t, e := c.Create(ctx, key, req)
	if e != nil {
		return studio.Task{}, e
	}
	return klingTask(t), nil
}
func (a Kling) Poll(ctx context.Context, p studio.Provider, key, id string, op studio.Operation) (studio.Task, error) {
	c, e := kling.New(p.BaseURL, a.HTTP)
	if e != nil {
		return studio.Task{}, e
	}
	t, e := c.Poll(ctx, key, id, klingOp(op))
	return klingTask(t), e
}
func klingTask(t kling.Task) studio.Task {
	return studio.Task{ID: t.ID, Status: t.State, URL: t.OutputURL, Error: t.Error}
}
func (a Kling) Download(ctx context.Context, p studio.Provider, key, raw string) (io.ReadCloser, error) {
	return download(ctx, a.HTTP, raw, "")
}

func klingRequest(r studio.ProviderRequest) kling.Request {
	req := kling.Request{Operation: klingOp(r.Request.Operation), Prompt: r.Request.Prompt, Duration: r.Request.Duration, AspectRatio: r.Request.Ratio, Resolution: r.Request.Resolution, Audio: ""}
	for _, m := range r.Media {
		kind := m.Role
		switch kind {
		case "reference_image":
			kind = "refer_image"
		case "reference_video":
			kind = "feature_video"
		}
		req.References = append(req.References, kling.Reference{Kind: kind, Image: m.Bytes, URL: m.URL})
	}
	return req
}
