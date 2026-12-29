// Package wan implements the current official workspace-scoped Wan 3.0
// asynchronous video protocol. It never implicitly uploads or downloads files.
package wan

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type Operation string

const (
	TextToVideo      Operation = "text-to-video"
	ImageToVideo     Operation = "image-to-video"
	ReferenceToVideo Operation = "reference-to-video"
)

type Request struct {
	Model                   string
	Operation               Operation
	Prompt                  string
	Duration                int
	Resolution, AspectRatio string
	Audio                   *bool
	References              []Reference
}
type Reference struct {
	Kind, URL string
	Image     []byte
	// DurationSeconds is optional known video/audio metadata. The provider
	// validates remote media, never fetched by this client.
	DurationSeconds float64
}
type Task struct{ ID, State, OutputURL, Error string }
type Client struct {
	base *url.URL
	http *http.Client
}

// New requires the workspace and region-specific base URL (there is no
// universal default for Wan3). Plaintext is limited to loopback tests.
func New(baseURL string, httpClient *http.Client) (*Client, error) {
	u, e := url.Parse(baseURL)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("请配置万相业务空间的地域服务地址")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return nil, errors.New("万相服务地址必须使用 HTTPS")
		}
	}
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	clone := *httpClient
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if clone.Timeout <= 0 || clone.Timeout > 90*time.Second {
		clone.Timeout = 90 * time.Second
	}
	return &Client{u, &clone}, nil
}

type media struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}
type input struct {
	Prompt string  `json:"prompt,omitempty"`
	Media  []media `json:"media,omitempty"`
}
type parameters struct {
	Duration   int    `json:"duration"`
	Resolution string `json:"resolution,omitempty"`
	Ratio      string `json:"ratio,omitempty"`
	Audio      *bool  `json:"audio,omitempty"`
}
type body struct {
	Model      string     `json:"model"`
	Input      input      `json:"input"`
	Parameters parameters `json:"parameters"`
}
type output struct {
	ID    string `json:"task_id"`
	State string `json:"task_status"`
	URL   string `json:"video_url"`
}
type response struct {
	Code   string `json:"code"`
	Output output `json:"output"`
}

var taskID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,256}$`)

func httpsURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}
func mediaURL(raw string) bool {
	if httpsURL(raw) {
		return true
	}
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "oss" && u.Host == "dashscope-instant" && u.Path != "" && u.Path != "/" && u.User == nil && u.Fragment == ""
}

// PNG header color types 4 and 6 include alpha. An optional tRNS
// chunk introduces transparency to grayscale, RGB or indexed PNG. DecodeConfig
// alone cannot distinguish opaque RGB from all transparency cases.
func opaquePNG(data []byte) bool {
	if len(data) < 33 || data[25] == 4 || data[25] == 6 {
		return false
	}
	for offset := 8; offset+12 <= len(data); {
		n := int64(binary.BigEndian.Uint32(data[offset : offset+4]))
		if n > int64(len(data)-offset-12) {
			return false
		}
		kind := string(data[offset+4 : offset+8])
		if kind == "tRNS" {
			return false
		}
		if kind == "IEND" {
			return true
		}
		offset += 12 + int(n)
	}
	return false
}
func makeBody(r Request) (body, error) {
	model := r.Model
	if model == "" {
		model = "wan3.0-video"
	}
	if model != "wan3.0-video" && model != "wan3.0-video-prime" {
		return body{}, errors.New("当前接入仅支持万相3.0视频模型")
	}
	if utf8.RuneCountInString(r.Prompt) > 20000 || strings.TrimSpace(r.Prompt) == "" && len(r.References) == 0 {
		return body{}, errors.New("请输入有效提示词或参考素材")
	}
	d := r.Duration
	if d == 0 {
		d = 5
	}
	if d != -1 && (d < 2 || d > 30) {
		return body{}, errors.New("万相视频时长须为2至30秒或智能时长")
	}
	res := strings.ToUpper(r.Resolution)
	if res != "" && !slices.Contains([]string{"480P", "720P", "1080P"}, res) {
		return body{}, errors.New("万相视频分辨率不支持")
	}
	if r.AspectRatio != "" && !slices.Contains([]string{"adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16"}, r.AspectRatio) {
		return body{}, errors.New("万相视频比例不支持")
	}
	b := body{Model: model, Input: input{Prompt: r.Prompt}, Parameters: parameters{Duration: d, Resolution: res, Ratio: r.AspectRatio, Audio: r.Audio}}
	switch r.Operation {
	case TextToVideo:
		if len(r.References) != 0 || strings.TrimSpace(r.Prompt) == "" {
			return body{}, errors.New("文生视频仅接受提示词")
		}
	case ImageToVideo:
		if len(r.References) == 0 || len(r.References) > 2 {
			return body{}, errors.New("图生视频只接受首帧或首尾帧")
		}
	case ReferenceToVideo:
		if len(r.References) == 0 || len(r.References) > 20 {
			return body{}, errors.New("参考生视频素材数量不正确")
		}
	default:
		return body{}, errors.New("万相生成类型不支持")
	}
	counts := map[string]int{}
	totalBytes := 0
	videoSeconds, audioSeconds := 0.0, 0.0
	for _, ref := range r.References {
		isImage := ref.Kind == "first_frame" || ref.Kind == "last_frame" || ref.Kind == "reference_image"
		if r.Operation == ImageToVideo && ref.Kind != "first_frame" && ref.Kind != "last_frame" || r.Operation == ReferenceToVideo && !slices.Contains([]string{"reference_image", "reference_video", "reference_audio"}, ref.Kind) {
			return body{}, errors.New("首尾帧和参考素材类型不能混用")
		}
		counts[ref.Kind]++
		if (ref.URL == "") == (len(ref.Image) == 0) || ref.URL != "" && !mediaURL(ref.URL) {
			return body{}, errors.New("参考素材须为 HTTPS 或官方临时 OSS URL，或有效图片")
		}
		raw := ref.URL
		if len(ref.Image) > 0 {
			totalBytes += len(ref.Image)
			if !isImage || len(ref.Image) > 20_000_000 || totalBytes > 60_000_000 {
				return body{}, errors.New("当前图片输入大小超限，视频和音频必须提供有效地址")
			}
			cfg, f, e := image.DecodeConfig(bytes.NewReader(ref.Image))
			if e != nil || f != "jpeg" && f != "png" || cfg.Width < 240 || cfg.Width > 8000 || cfg.Height < 240 || cfg.Height > 8000 || float64(cfg.Width)/float64(cfg.Height) > 8 || float64(cfg.Height)/float64(cfg.Width) > 8 {
				return body{}, errors.New("参考图需为符合尺寸和比例的 JPEG/PNG")
			}
			if f == "png" && !opaquePNG(ref.Image) {
				return body{}, errors.New("万相不支持带透明通道的PNG；请使用不透明JPEG或PNG")
			}
			raw = "data:image/" + f + ";base64," + base64.StdEncoding.EncodeToString(ref.Image)
		}
		if ref.DurationSeconds != 0 && (ref.Kind == "reference_video" || ref.Kind == "reference_audio") {
			if math.IsNaN(ref.DurationSeconds) || math.IsInf(ref.DurationSeconds, 0) || ref.DurationSeconds < 1 || ref.DurationSeconds > 15 {
				return body{}, errors.New("万相单个参考视频或音频时长须为1至15秒")
			}
			if ref.Kind == "reference_video" {
				videoSeconds += ref.DurationSeconds
			} else {
				audioSeconds += ref.DurationSeconds
			}
		}
		b.Input.Media = append(b.Input.Media, media{ref.Kind, raw})
	}
	if r.Operation == ImageToVideo && (counts["first_frame"] != 1 || counts["last_frame"] > 1) {
		return body{}, errors.New("图生视频必须有一张首帧，最多一张尾帧")
	}
	if counts["reference_image"] > 10 || counts["reference_video"] > 5 || counts["reference_audio"] > 5 || videoSeconds > 15 || audioSeconds > 15 || d > 0 && videoSeconds+float64(d) > 30 {
		return body{}, errors.New("万相参考素材数量或已知时长超过限制")
	}
	return b, nil
}
func (c *Client) call(ctx context.Context, token, method, path string, b any) (output, error) {
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return output{}, errors.New("万相 API 密钥无效")
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	var reader io.Reader
	if b != nil {
		raw, e := json.Marshal(b)
		if e != nil {
			return output{}, errors.New("万相请求序列化失败")
		}
		reader = bytes.NewReader(raw)
	}
	r, e := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if e != nil {
		return output{}, errors.New("万相请求无效")
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Accept", "application/json")
	if b != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-DashScope-Async", "enable")
	}
	resp, e := c.http.Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return output{}, ctx.Err()
		}
		return output{}, errors.New("万相网络请求失败，提交状态请在供应商后台确认")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return output{}, fmt.Errorf("万相请求失败（HTTP %d）", resp.StatusCode)
	}
	const maxBody = 4 << 20
	raw, e := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if e != nil || len(raw) > maxBody {
		return output{}, errors.New("万相响应读取失败或过大")
	}
	var data response
	if e = json.Unmarshal(raw, &data); e != nil {
		return output{}, errors.New("万相响应格式无效")
	}
	// The remote textual code/message can contain arbitrary user input.
	if data.Code != "" {
		return output{}, errors.New("万相拒绝请求，请核对地域、密钥和参数")
	}
	return data.Output, nil
}
func normalize(out output) (Task, error) {
	if !taskID.MatchString(out.ID) {
		return Task{}, errors.New("万相响应缺少有效任务 ID")
	}
	task := Task{ID: out.ID}
	switch out.State {
	case "PENDING":
		task.State = "pending"
	case "RUNNING":
		task.State = "running"
	case "SUCCEEDED":
		if !httpsURL(out.URL) {
			return Task{}, errors.New("万相任务成功但没有有效视频地址")
		}
		task.State = "succeeded"
		task.OutputURL = out.URL
	case "FAILED":
		task.State = "failed"
		task.Error = "万相生成失败，请在供应商后台查看详情"
	case "CANCELED":
		task.State = "cancelled"
		task.Error = "万相任务已取消"
	case "UNKNOWN":
		task.State = "unknown"
		task.Error = "万相任务不存在或查询已过期，请勿自动重复生成"
	default:
		return Task{}, errors.New("万相返回未知任务状态")
	}
	return task, nil
}
func (c *Client) Create(ctx context.Context, token string, req Request) (Task, error) {
	b, e := makeBody(req)
	if e != nil {
		return Task{}, e
	}
	out, e := c.call(ctx, token, "POST", "/api/v1/services/aigc/video-generation/video-synthesis", b)
	if e != nil {
		return Task{}, e
	}
	return normalize(out)
}
func (c *Client) Poll(ctx context.Context, token, id string) (Task, error) {
	if !taskID.MatchString(id) {
		return Task{}, errors.New("万相任务 ID 无效")
	}
	out, e := c.call(ctx, token, "GET", "/api/v1/tasks/"+id, nil)
	if e != nil {
		return Task{}, e
	}
	if out.ID != id {
		return Task{}, errors.New("万相没有返回指定任务")
	}
	return normalize(out)
}
