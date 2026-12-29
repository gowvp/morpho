// Package kling implements the official Kling 4.0 task protocol. It never uploads
// files implicitly or downloads provider results.
package kling

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

const DefaultBaseURL = "https://api-singapore.klingai.com"

type Operation string

const (
	TextToVideo  Operation = "text-to-video"
	ImageToVideo Operation = "image-to-video"
	OmniVideo    Operation = "omni-video"
)

type Request struct {
	Operation                                      Operation
	Prompt                                         string
	Duration                                       int
	Resolution, AspectRatio, Audio, ExternalTaskID string
	References                                     []Reference
}

// Reference accepts an explicit HTTPS URL or authorized JPEG/PNG bytes for image inputs.
type Reference struct {
	Kind, ID, URL string
	Image         []byte
}

// Task State is one of pending, running, succeeded or failed.
type Task struct{ ID, State, OutputURL, Error string }

type Client struct {
	base *url.URL
	http *http.Client
}

func New(baseURL string, httpClient *http.Client) (*Client, error) {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	u, e := url.Parse(baseURL)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("可灵服务地址无效")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return nil, errors.New("可灵服务地址必须使用 HTTPS")
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	clone := *httpClient
	// A redirected generation POST can transmit the key or submit a second job.
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if clone.Timeout <= 0 || clone.Timeout > 90*time.Second {
		clone.Timeout = 90 * time.Second
	}
	return &Client{base: u, http: &clone}, nil
}

type content struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	URL  string `json:"url,omitempty"`
	ID   string `json:"id,omitempty"`
}
type settings struct {
	Duration    int    `json:"duration"`
	Resolution  string `json:"resolution,omitempty"`
	AspectRatio string `json:"aspect_ratio,omitempty"`
	Audio       string `json:"audio,omitempty"`
}
type options struct {
	ExternalTaskID string `json:"external_task_id"`
}
type createBody struct {
	Contents []content `json:"contents"`
	Settings settings  `json:"settings"`
	Options  *options  `json:"options,omitempty"`
}
type providerOutput struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}
type providerTask struct {
	ID      string           `json:"id"`
	Status  string           `json:"status"`
	Outputs []providerOutput `json:"outputs"`
}
type response struct {
	Code *int            `json:"code"`
	Data json.RawMessage `json:"data"`
}

func validOp(op Operation) bool { return op == TextToVideo || op == ImageToVideo || op == OmniVideo }
func secureURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}
func makeBody(req Request) (createBody, error) {
	if !validOp(req.Operation) || strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > 16<<10 {
		return createBody{}, errors.New("可灵生成类型或提示词无效")
	}
	if req.Duration < 3 || req.Duration > 30 {
		return createBody{}, errors.New("可灵视频时长须为3至30秒")
	}
	if req.Resolution != "" && !slices.Contains([]string{"720p", "1080p"}, req.Resolution) {
		return createBody{}, errors.New("当前接入仅支持720p和1080p")
	}
	if req.AspectRatio != "" && !slices.Contains([]string{"21:9", "16:9", "9:16", "1:1", "4:3", "3:4", "adaptive"}, req.AspectRatio) {
		return createBody{}, errors.New("可灵视频比例不支持")
	}
	if req.Audio != "" && req.Audio != "native" && req.Audio != "original" {
		return createBody{}, errors.New("可灵音频模式不支持")
	}
	if len(req.ExternalTaskID) > 128 {
		return createBody{}, errors.New("任务关联 ID 过长")
	}
	if req.Operation == TextToVideo && len(req.References) > 0 || req.Operation == ImageToVideo && len(req.References) != 1 || len(req.References) > 15 {
		return createBody{}, errors.New("当前生成类型的参考素材数量不正确")
	}
	b := createBody{Contents: []content{{Type: "prompt", Text: req.Prompt}}, Settings: settings{req.Duration, req.Resolution, req.AspectRatio, req.Audio}}
	if req.ExternalTaskID != "" {
		b.Options = &options{req.ExternalTaskID}
	}
	seenIDs := map[string]bool{}
	counts := map[string]int{}
	totalBytes := 0
	for _, ref := range req.References {
		isImage := slices.Contains([]string{"first_frame", "middle_frame", "last_frame", "refer_image"}, ref.Kind)
		isVideo := ref.Kind == "feature_video" || ref.Kind == "base_video"
		if !isImage && !isVideo || req.Operation == ImageToVideo && ref.Kind != "first_frame" {
			return createBody{}, errors.New("参考素材类型不支持")
		}
		counts[ref.Kind]++
		if ref.ID != "" {
			if len(ref.ID) > 128 || seenIDs[ref.ID] {
				return createBody{}, errors.New("参考素材 ID 无效或重复")
			}
			seenIDs[ref.ID] = true
		}
		if (ref.URL == "") == (len(ref.Image) == 0) || ref.URL != "" && !secureURL(ref.URL) {
			return createBody{}, errors.New("参考素材需要 HTTPS 地址或有效图片")
		}
		raw := ref.URL
		if len(ref.Image) > 0 {
			totalBytes += len(ref.Image)
			if !isImage || len(ref.Image) > 30_000_000 || totalBytes > 60_000_000 {
				return createBody{}, errors.New("图片大小超过当前接入限制，视频仅接受 HTTPS 地址")
			}
			cfg, format, e := image.DecodeConfig(bytes.NewReader(ref.Image))
			if e != nil || (format != "jpeg" && format != "png") || cfg.Width < 300 || cfg.Height < 300 || float64(cfg.Width)/float64(cfg.Height) < 0.4 || float64(cfg.Width)/float64(cfg.Height) > 2.5 {
				return createBody{}, errors.New("参考图需为 JPEG/PNG、最小300像素且比例符合限制")
			}
			raw = base64.StdEncoding.EncodeToString(ref.Image)
		}
		b.Contents = append(b.Contents, content{Type: ref.Kind, URL: raw, ID: ref.ID})
	}
	imageCount := counts["first_frame"] + counts["middle_frame"] + counts["last_frame"] + counts["refer_image"]
	videoCount := counts["base_video"] + counts["feature_video"]
	if imageCount > 10 || videoCount > 5 || counts["base_video"] > 1 || counts["first_frame"] > 1 || counts["last_frame"] > 1 {
		return createBody{}, errors.New("参考素材数量超出限制")
	}
	if req.Audio == "original" && (req.Operation != OmniVideo || videoCount == 0) {
		return createBody{}, errors.New("保留原声音频需要参考视频")
	}
	if req.Operation == OmniVideo && len(req.References) == 0 {
		return createBody{}, errors.New("参考生成至少需要一项素材")
	}
	return b, nil
}

func normalize(t providerTask) (Task, error) {
	if t.ID == "" {
		return Task{}, errors.New("可灵响应缺少任务 ID")
	}
	out := Task{ID: t.ID}
	switch t.Status {
	case "submitted":
		out.State = "pending"
	case "processing":
		out.State = "running"
	case "failed":
		out.State = "failed"
		out.Error = "可灵生成任务失败，请在供应商后台查看详情"
	case "succeeded":
		for _, v := range t.Outputs {
			if v.Type == "video" && secureURL(v.URL) {
				out.State = "succeeded"
				out.OutputURL = v.URL
				return out, nil
			}
		}
		return Task{}, errors.New("可灵任务成功但未返回可用视频地址")
	default:
		return Task{}, errors.New("可灵返回未知任务状态")
	}
	return out, nil
}
func (c *Client) call(ctx context.Context, token, method, path string, query url.Values, body any) (json.RawMessage, error) {
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, errors.New("可灵 API 密钥无效")
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = query.Encode()
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, errors.New("可灵请求序列化失败")
		}
		reader = bytes.NewReader(b)
	}
	r, e := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if e != nil {
		return nil, errors.New("可灵请求无效")
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, e := c.http.Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Never relay an arbitrary transport message which could include credentials.
		return nil, errors.New("可灵网络请求失败，提交状态请在供应商后台确认")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("可灵请求失败（HTTP %d）", resp.StatusCode)
	}
	const maxResponse = 4 << 20
	raw, e := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if e != nil || len(raw) > maxResponse {
		return nil, errors.New("可灵响应读取失败或过大")
	}
	var v response
	if e = json.Unmarshal(raw, &v); e != nil || v.Code == nil {
		return nil, errors.New("可灵响应格式无效")
	}
	if *v.Code != 0 {
		return nil, fmt.Errorf("可灵请求失败（供应商代码 %d）", *v.Code)
	}
	if len(v.Data) == 0 {
		return nil, errors.New("可灵响应缺少任务结果")
	}
	return v.Data, nil
}
func (c *Client) Create(ctx context.Context, token string, req Request) (Task, error) {
	body, e := makeBody(req)
	if e != nil {
		return Task{}, e
	}
	raw, e := c.call(ctx, token, "POST", "/"+string(req.Operation)+"/kling-4.0", nil, body)
	if e != nil {
		return Task{}, e
	}
	var t providerTask
	if e = json.Unmarshal(raw, &t); e != nil {
		return Task{}, errors.New("可灵创建任务响应格式无效")
	}
	return normalize(t)
}
func (c *Client) Poll(ctx context.Context, token, id string, op Operation) (Task, error) {
	if !validOp(op) || strings.TrimSpace(id) == "" || len(id) > 256 || strings.ContainsAny(id, ",\r\n") {
		return Task{}, errors.New("可灵任务 ID 或类型无效")
	}
	raw, e := c.call(ctx, token, "GET", "/tasks", url.Values{"task_ids": {id}}, nil)
	if e != nil {
		return Task{}, e
	}
	var tasks []providerTask
	if e = json.Unmarshal(raw, &tasks); e != nil {
		return Task{}, errors.New("可灵任务查询响应格式无效")
	}
	for _, t := range tasks {
		if t.ID == id {
			return normalize(t)
		}
	}
	return Task{}, errors.New("可灵未返回指定任务")
}
