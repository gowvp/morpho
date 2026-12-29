package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// CompatibleVideo is deliberately not the retired OpenAI service. Only an
// explicitly supplied compatible HTTPS gateway can enable this protocol.
type CompatibleVideo struct{ HTTP *http.Client }

func (CompatibleVideo) Operations() []studio.Operation {
	return []studio.Operation{studio.TextToVideo, studio.ImageToVideo}
}
func (CompatibleVideo) RequiresKey() bool      { return true }
func (CompatibleVideo) DefaultBaseURL() string { return "" }
func (CompatibleVideo) ValidateProvider(p studio.Provider) error {
	u, e := url.Parse(p.BaseURL)
	if e != nil || u.Hostname() == "" || strings.EqualFold(u.Hostname(), "api.openai.com") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".openai.com") {
		return errors.New("请配置自有兼容视频网关；OpenAI官方Videos已停止服务")
	}
	return nil
}
func (CompatibleVideo) Validate(r studio.ProviderRequest) error {
	if !slices.Contains([]int{4, 8, 12}, r.Request.Duration) {
		return errors.New("兼容视频协议仅支持4/8/12秒")
	}
	if !slices.Contains([]string{"16:9", "9:16"}, r.Request.Ratio) {
		return errors.New("兼容视频协议仅支持横屏或竖屏")
	}
	if r.Request.Resolution != "720p" && r.Request.Resolution != "1080p" {
		return errors.New("兼容视频协议仅支持720p与1080p（由网关实际能力决定）")
	}
	if r.Request.Operation == studio.ImageToVideo && (len(r.Media) != 1 || r.Media[0].Role != "first_frame" || r.Media[0].URL != "" || !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, r.Media[0].MIME)) {
		return errors.New("兼容图生视频仅支持本地首帧图片")
	}
	return nil
}

type compatibleTask struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
}

func validTaskID(id string) bool {
	return id != "" && len(id) <= 256 && !strings.ContainsAny(id, "/\\?#% \r\n\t") && id != "." && id != ".."
}
func normalizeCompatible(p studio.Provider, t compatibleTask) (studio.Task, error) {
	if !validTaskID(t.ID) {
		return studio.Task{}, errors.New("视频网关返回无效任务编号")
	}
	out := studio.Task{ID: t.ID, Progress: t.Progress}
	switch t.Status {
	case "queued", "in_progress", "processing":
		out.Status = "running"
	case "completed", "succeeded":
		out.Status = "succeeded"
		out.URL = endpoint(p.BaseURL, "/videos/"+url.PathEscape(t.ID)+"/content")
	case "failed", "cancelled":
		out.Status = "failed"
		out.Error = "视频网关任务失败"
	default:
		return out, errors.New("视频网关状态未知")
	}
	return out, nil
}
func (a CompatibleVideo) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	if e := a.ValidateProvider(p); e != nil {
		return studio.Task{}, &studio.SubmitError{Message: e.Error(), Definite: true}
	}
	if e := a.Validate(r); e != nil {
		return studio.Task{}, &studio.SubmitError{Message: e.Error(), Definite: true}
	}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	size := "1280x720"
	if r.Request.Ratio == "9:16" {
		size = "720x1280"
	}
	if r.Request.Resolution == "1080p" {
		if r.Request.Ratio == "16:9" {
			size = "1920x1080"
		} else {
			size = "1080x1920"
		}
	}
	for k, v := range map[string]string{"model": p.Model, "prompt": r.Request.Prompt, "seconds": strconv.Itoa(r.Request.Duration), "size": size} {
		if e := w.WriteField(k, v); e != nil {
			return studio.Task{}, e
		}
	}
	if len(r.Media) == 1 {
		m := r.Media[0]
		part, e := w.CreateFormFile("input_reference", "input."+strings.TrimPrefix(m.MIME, "image/"))
		if e != nil {
			return studio.Task{}, e
		}
		if _, e = part.Write(m.Bytes); e != nil {
			return studio.Task{}, e
		}
	}
	if e := w.Close(); e != nil {
		return studio.Task{}, e
	}
	var t compatibleTask
	if e := send(ctx, a.HTTP, "POST", endpoint(p.BaseURL, "/videos"), key, w.FormDataContentType(), &b, &t); e != nil {
		return studio.Task{}, e
	}
	return normalizeCompatible(p, t)
}
func (a CompatibleVideo) Poll(ctx context.Context, p studio.Provider, key, id string, op studio.Operation) (studio.Task, error) {
	if !validTaskID(id) {
		return studio.Task{}, errors.New("无效任务编号")
	}
	var t compatibleTask
	if e := send(ctx, a.HTTP, "GET", endpoint(p.BaseURL, "/videos/"+url.PathEscape(id)), key, "", nil, &t); e != nil {
		return studio.Task{}, e
	}
	if t.ID != id {
		return studio.Task{}, errors.New("任务编号不一致")
	}
	return normalizeCompatible(p, t)
}
func (a CompatibleVideo) Download(ctx context.Context, p studio.Provider, key, raw string) (io.ReadCloser, error) {
	if e := a.ValidateProvider(p); e != nil {
		return nil, e
	}
	prefix := endpoint(p.BaseURL, "/videos/")
	if !strings.HasPrefix(raw, prefix) || !strings.HasSuffix(raw, "/content") {
		return nil, errors.New("非法视频下载地址")
	}
	id := strings.TrimSuffix(strings.TrimPrefix(raw, prefix), "/content")
	if !validTaskID(id) {
		return nil, fmt.Errorf("非法视频编号")
	}
	return download(ctx, a.HTTP, raw, key)
}
