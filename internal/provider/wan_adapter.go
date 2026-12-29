package provider

import (
	"context"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/provider/wan"
	"io"
	"net/http"
	"slices"
)

type Wan struct{ HTTP *http.Client }

func (Wan) Operations() []studio.Operation {
	return []studio.Operation{studio.TextToVideo, studio.ImageToVideo, studio.ReferenceToVideo}
}
func (Wan) RequiresKey() bool      { return true }
func (Wan) DefaultBaseURL() string { return "" }
func (Wan) Validate(r studio.ProviderRequest) error {
	if !slices.Contains([]string{"wan3.0-video", "wan3.0-video-prime"}, r.Model) {
		return errors.New("万相当前接入 wan3.0-video / wan3.0-video-prime")
	}
	if r.Request.Duration < 2 || r.Request.Duration > 30 {
		return errors.New("万相时长须为2–30秒")
	}
	if !slices.Contains([]string{"480p", "720p", "1080p"}, r.Request.Resolution) {
		return errors.New("万相分辨率须为480p、720p或1080p")
	}
	var first, last int
	for _, m := range r.Media {
		if m.Role == "first_frame" {
			first++
		}
		if m.Role == "last_frame" {
			last++
		}
		if r.Request.Operation == studio.ImageToVideo && !slices.Contains([]string{"first_frame", "last_frame"}, m.Role) {
			return errors.New("图生视频仅支持首尾帧")
		}
		if r.Request.Operation == studio.ReferenceToVideo && !slices.Contains([]string{"reference_image", "reference_video", "reference_audio"}, m.Role) {
			return errors.New("参考生成仅支持参考图、视频、音频")
		}
		if m.URL == "" && (!slices.Contains([]string{"image/jpeg", "image/png"}, m.MIME) || m.Role == "reference_video" || m.Role == "reference_audio") {
			return errors.New("本地素材只支持JPEG/PNG，视频和音频须为授权HTTPS URL")
		}
	}
	if r.Request.Operation == studio.ImageToVideo && (first != 1 || last > 1) {
		return errors.New("需要一张首帧图片，尾帧可选")
	}
	// Metadata-only checks run at enqueue; bytes are checked before the durable submitting transition.
	for _, m := range r.Media {
		if m.URL == "" && len(m.Bytes) == 0 {
			return nil
		}
	}
	return wan.ValidateRequest(wanRequest(r))
}
func wanOp(op studio.Operation) wan.Operation {
	switch op {
	case studio.TextToVideo:
		return wan.TextToVideo
	case studio.ImageToVideo:
		return wan.ImageToVideo
	default:
		return wan.ReferenceToVideo
	}
}
func (a Wan) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	if e := a.Validate(r); e != nil {
		return studio.Task{}, &studio.SubmitError{Message: e.Error(), Definite: true}
	}
	c, e := wan.New(p.BaseURL, a.HTTP)
	if e != nil {
		return studio.Task{}, &studio.SubmitError{Message: "万相配置无效", Definite: true}
	}
	req := wanRequest(r)
	t, e := c.Create(ctx, key, req)
	return wanTask(t), e
}
func (a Wan) Poll(ctx context.Context, p studio.Provider, key, id string, op studio.Operation) (studio.Task, error) {
	c, e := wan.New(p.BaseURL, a.HTTP)
	if e != nil {
		return studio.Task{}, e
	}
	t, e := c.Poll(ctx, key, id)
	return wanTask(t), e
}
func wanTask(t wan.Task) studio.Task {
	state := t.State
	if state == "cancelled" {
		state = "failed"
	}
	return studio.Task{ID: t.ID, Status: state, URL: t.OutputURL, Error: t.Error}
}
func (a Wan) Download(ctx context.Context, p studio.Provider, key, raw string) (io.ReadCloser, error) {
	return download(ctx, a.HTTP, raw, "")
}

func wanRequest(r studio.ProviderRequest) wan.Request {
	audio := false
	req := wan.Request{Model: r.Model, Operation: wanOp(r.Request.Operation), Prompt: r.Request.Prompt, Duration: r.Request.Duration, Resolution: r.Request.Resolution, AspectRatio: r.Request.Ratio, Audio: &audio}
	for _, m := range r.Media {
		req.References = append(req.References, wan.Reference{Kind: m.Role, Image: m.Bytes, URL: m.URL})
	}
	return req
}
