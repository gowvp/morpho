package provider

import (
	"context"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/provider/seedance"
	"io"
	"net/http"
	"slices"
	"strings"
)

type Seedance struct{ HTTP *http.Client }

func (Seedance) Operations() []studio.Operation {
	return []studio.Operation{studio.TextToVideo, studio.ImageToVideo, studio.ReferenceToVideo}
}
func (Seedance) RequiresKey() bool      { return true }
func (Seedance) DefaultBaseURL() string { return seedance.DefaultBaseURL }
func (Seedance) Validate(r studio.ProviderRequest) error {
	if r.Request.Duration < 4 || r.Request.Duration > 15 {
		return errors.New("当前保守Seedance配置时长须为4–15秒")
	}
	if r.Request.Resolution != "720p" {
		return errors.New("当前保守Seedance配置支持720p")
	}
	if r.Request.Operation == studio.ImageToVideo && r.Request.Ratio != "adaptive" && r.Request.Ratio != "" {
		return errors.New("图生视频比例跟随首帧")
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
			return errors.New("本地素材只支持JPEG或PNG，视频和音频须为授权HTTPS URL")
		}
	}
	if r.Request.Operation == studio.ImageToVideo && (first != 1 || last > 1) {
		return errors.New("需要一张首帧图片，尾帧可选")
	}
	if strings.TrimSpace(r.Model) == "" {
		return errors.New("请配置模型或Endpoint ID")
	}
	// Metadata-only checks run at enqueue; bytes are checked before the durable submitting transition.
	for _, m := range r.Media {
		if m.URL == "" && len(m.Bytes) == 0 {
			return nil
		}
	}
	return seedance.ValidateRequest(seedanceRequest(r))
}
func seedanceOp(op studio.Operation) seedance.Operation {
	switch op {
	case studio.TextToVideo:
		return seedance.TextToVideo
	case studio.ImageToVideo:
		return seedance.ImageToVideo
	default:
		return seedance.ReferenceToVideo
	}
}
func (a Seedance) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	if e := a.Validate(r); e != nil {
		return studio.Task{}, &studio.SubmitError{Message: e.Error(), Definite: true}
	}
	c, e := seedance.New(p.BaseURL, a.HTTP)
	if e != nil {
		return studio.Task{}, &studio.SubmitError{Message: "Seedance配置无效", Definite: true}
	}
	req := seedanceRequest(r)
	t, e := c.Create(ctx, key, req)
	return seedanceTask(t), e
}
func (a Seedance) Poll(ctx context.Context, p studio.Provider, key, id string, op studio.Operation) (studio.Task, error) {
	c, e := seedance.New(p.BaseURL, a.HTTP)
	if e != nil {
		return studio.Task{}, e
	}
	t, e := c.Poll(ctx, key, id)
	return seedanceTask(t), e
}
func seedanceTask(t seedance.Task) studio.Task {
	state := t.State
	if state == "cancelled" {
		state = "failed"
	} else if state == "expired" {
		state = "unknown"
	}
	return studio.Task{ID: t.ID, Status: state, URL: t.OutputURL, Error: t.Error}
}
func (a Seedance) Download(ctx context.Context, p studio.Provider, key, raw string) (io.ReadCloser, error) {
	return download(ctx, a.HTTP, raw, "")
}

func seedanceRequest(r studio.ProviderRequest) seedance.Request {
	audio := false
	req := seedance.Request{Model: r.Model, Operation: seedanceOp(r.Request.Operation), Prompt: r.Request.Prompt, Duration: r.Request.Duration, Resolution: r.Request.Resolution, AspectRatio: r.Request.Ratio, Audio: &audio}
	for _, m := range r.Media {
		req.References = append(req.References, seedance.Reference{Kind: m.Role, Image: m.Bytes, URL: m.URL})
	}
	return req
}
