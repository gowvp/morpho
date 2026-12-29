// Package seedance is the Ark video-generation REST adapter. It does not
// upload local videos, bypass reference-identity policies, or download results.
package seedance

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
	"regexp"
	"slices"
	"strings"
	"time"
)

const DefaultBaseURL = "https://ark.cn-beijing.volces.com"
const taskPath = "/api/v3/contents/generations/tasks"

type Operation string

const (
	TextToVideo      Operation = "text-to-video"
	ImageToVideo     Operation = "image-to-video"
	ReferenceToVideo Operation = "reference-to-video"
)

type Request struct {
	Model, Profile          string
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
}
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
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("火山方舟服务地址无效")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())) {
			return nil, errors.New("火山方舟服务地址必须使用 HTTPS")
		}
	}
	// Accept both regional hostname and its official /api/v3 SDK base URL.
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/api/v3")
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

type source struct {
	URL string `json:"url"`
}
type content struct {
	Type     string  `json:"type"`
	Text     string  `json:"text,omitempty"`
	Role     string  `json:"role,omitempty"`
	ImageURL *source `json:"image_url,omitempty"`
	VideoURL *source `json:"video_url,omitempty"`
	AudioURL *source `json:"audio_url,omitempty"`
}
type body struct {
	Model      string    `json:"model"`
	Content    []content `json:"content"`
	Duration   int       `json:"duration"`
	Resolution string    `json:"resolution,omitempty"`
	Ratio      string    `json:"ratio,omitempty"`
	Audio      *bool     `json:"generate_audio,omitempty"`
	OmniType   string    `json:"omni_reference_task_type,omitempty"`
}
type response struct {
	ID      string `json:"id"`
	State   string `json:"status"`
	Content struct {
		VideoURL string `json:"video_url"`
	} `json:"content"`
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
	return e == nil && u.Scheme == "asset" && taskID.MatchString(u.Host) && u.Path == "" && u.RawQuery == "" && u.User == nil && u.Fragment == ""
}

type capability struct {
	maxDuration, images, videos, audios int
	resolutions                         []string
	advanced                            bool
}

var versionedModelName = regexp.MustCompile(`^(?:doubao-)?seedance-(2)[.-]([056])(?:-(flash|fast|mini))?(?:-[0-9]{6,8})?$`)

func caps(model, profile string) (capability, error) {
	// Official dated model names use "2-5" (e.g. doubao-seedance-2-5-260628)
	// while documentation uses "2.5". Opaque endpoint IDs remain conservative.
	if known := versionedModelName.FindStringSubmatch(strings.ToLower(model)); known != nil {
		inferred := known[1] + "." + known[2]
		if known[3] != "" {
			inferred += "-" + known[3]
		}
		if profile != "" && profile != inferred {
			return capability{}, errors.New("Seedance 模型与能力配置不一致")
		}
		profile = inferred
	}

	switch profile {
	case "2.6":
		return capability{30, 30, 10, 10, []string{"720p", "1080p", "4k"}, true}, nil
	case "2.6-flash":
		return capability{30, 10, 5, 5, []string{"480p", "720p", "1080p"}, true}, nil
	case "2.5":
		return capability{30, 30, 10, 10, []string{"480p", "720p", "1080p", "4k"}, true}, nil
	case "2.5-flash":
		return capability{30, 10, 5, 5, []string{"480p", "720p"}, true}, nil
	case "2.0":
		return capability{15, 9, 3, 3, []string{"480p", "720p", "1080p", "4k"}, false}, nil
	case "2.0-mini", "2.0-fast":
		return capability{15, 9, 3, 3, []string{"480p", "720p"}, false}, nil
	case "":
		return capability{15, 9, 3, 3, []string{"720p"}, false}, nil
	default:
		return capability{}, errors.New("Seedance 模型能力配置不支持")
	}
}
func makeBody(r Request) (body, error) {
	if strings.TrimSpace(r.Model) == "" || len(r.Model) > 256 || strings.ContainsAny(r.Model, "\r\n") || len(r.Prompt) > 32<<10 {
		return body{}, errors.New("请输入有效的Seedance模型或Endpoint ID和提示词")
	}
	cap, e := caps(r.Model, r.Profile)
	if e != nil {
		return body{}, e
	}
	d := r.Duration
	if d == 0 {
		d = 5
	}
	if d != -1 && (d < 4 || d > cap.maxDuration) {
		return body{}, errors.New("Seedance 视频时长不符合当前模型能力")
	}
	res := strings.ToLower(r.Resolution)
	if res != "" && !slices.Contains(cap.resolutions, res) {
		return body{}, errors.New("Seedance 分辨率不符合当前模型能力")
	}
	if r.AspectRatio != "" && !slices.Contains([]string{"16:9", "4:3", "1:1", "3:4", "9:16", "21:9", "adaptive"}, r.AspectRatio) {
		return body{}, errors.New("Seedance 视频比例不支持")
	}
	b := body{Model: r.Model, Duration: d, Resolution: res, Ratio: r.AspectRatio, Audio: r.Audio}
	switch r.Operation {
	case TextToVideo:
		if len(r.References) != 0 || strings.TrimSpace(r.Prompt) == "" {
			return body{}, errors.New("文生视频仅接受提示词")
		}
	case ImageToVideo:
		if len(r.References) == 0 || len(r.References) > 2 {
			return body{}, errors.New("图生视频只接受首帧或首尾帧")
		}
		if cap.advanced && r.AspectRatio != "" && r.AspectRatio != "adaptive" {
			return body{}, errors.New("Seedance 2.5/2.6图生视频比例必须自适应首帧")
		}
	case ReferenceToVideo:
		if len(r.References) == 0 || len(r.References) > cap.images+cap.videos+cap.audios {
			return body{}, errors.New("参考素材数量不正确")
		}
		if cap.advanced {
			b.OmniType = "reference"
		}
	default:
		return body{}, errors.New("Seedance 生成类型不支持")
	}
	if strings.TrimSpace(r.Prompt) != "" {
		b.Content = append(b.Content, content{Type: "text", Text: r.Prompt})
	}
	counts := map[string]int{}
	totalBytes := 0
	for _, ref := range r.References {
		isImage := ref.Kind == "first_frame" || ref.Kind == "last_frame" || ref.Kind == "reference_image"
		if r.Operation == ImageToVideo && ref.Kind != "first_frame" && ref.Kind != "last_frame" || r.Operation == ReferenceToVideo && !slices.Contains([]string{"reference_image", "reference_video", "reference_audio"}, ref.Kind) {
			return body{}, errors.New("首尾帧和参考素材模式不能混用")
		}
		counts[ref.Kind]++
		if (ref.URL == "") == (len(ref.Image) == 0) || ref.URL != "" && !mediaURL(ref.URL) {
			return body{}, errors.New("参考素材须为HTTPS地址、授权素材 ID 或有效图片")
		}
		raw := ref.URL
		if len(ref.Image) > 0 {
			totalBytes += len(ref.Image)
			// Official total payload <64MB; 45MB raw provides headroom after Base64 expansion.
			if !isImage || len(ref.Image) >= 30_000_000 || totalBytes > 45_000_000 {
				return body{}, errors.New("图片输入超过当前大小限制，参考视频音频须为地址或素材ID")
			}
			cfg, f, e := image.DecodeConfig(bytes.NewReader(ref.Image))
			if e != nil || f != "jpeg" && f != "png" || cfg.Width < 300 || cfg.Width > 6000 || cfg.Height < 300 || cfg.Height > 6000 || float64(cfg.Width)/float64(cfg.Height) < 0.4 || float64(cfg.Width)/float64(cfg.Height) > 2.5 {
				return body{}, errors.New("参考图需为符合尺寸和比例的 JPEG/PNG")
			}
			raw = "data:image/" + f + ";base64," + base64.StdEncoding.EncodeToString(ref.Image)
		}
		c := content{Role: ref.Kind}
		switch {
		case isImage:
			c.Type = "image_url"
			c.ImageURL = &source{raw}
		case ref.Kind == "reference_video":
			c.Type = "video_url"
			c.VideoURL = &source{raw}
		case ref.Kind == "reference_audio":
			c.Type = "audio_url"
			c.AudioURL = &source{raw}
		default:
			return body{}, errors.New("Seedance 参考类型不支持")
		}
		b.Content = append(b.Content, c)
	}
	if r.Operation == ImageToVideo && (counts["first_frame"] != 1 || counts["last_frame"] > 1) {
		return body{}, errors.New("图生视频必须有一张首帧，最多一张尾帧")
	}
	if counts["reference_image"] > cap.images || counts["reference_video"] > cap.videos || counts["reference_audio"] > cap.audios || !cap.advanced && counts["reference_audio"] > 0 && counts["reference_image"]+counts["reference_video"] == 0 {
		return body{}, errors.New("参考素材组合或数量不符合当前Seedance模型能力")
	}
	return b, nil
}
func (c *Client) call(ctx context.Context, token, method, path string, b any) (response, error) {
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return response{}, errors.New("火山方舟 API 密钥无效")
	}
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	var reader io.Reader
	if b != nil {
		raw, e := json.Marshal(b)
		if e != nil || len(raw) > 64_000_000 {
			return response{}, errors.New("Seedance 请求格式或总大小不正确")
		}
		reader = bytes.NewReader(raw)
	}
	r, e := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if e != nil {
		return response{}, errors.New("Seedance 请求无效")
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Accept", "application/json")
	if b != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, e := c.http.Do(r)
	if e != nil {
		if ctx.Err() != nil {
			return response{}, ctx.Err()
		}
		return response{}, errors.New("Seedance 网络请求失败，提交状态请在供应商后台确认")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return response{}, fmt.Errorf("Seedance 请求失败（HTTP %d）", resp.StatusCode)
	}
	const maxBody = 4 << 20
	raw, e := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if e != nil || len(raw) > maxBody {
		return response{}, errors.New("Seedance 响应读取失败或过大")
	}
	var data response
	if e = json.Unmarshal(raw, &data); e != nil || !taskID.MatchString(data.ID) {
		return response{}, errors.New("Seedance 响应缺少有效任务 ID")
	}
	return data, nil
}
func normalize(data response) (Task, error) {
	task := Task{ID: data.ID}
	switch data.State {
	case "queued":
		task.State = "pending"
	case "running":
		task.State = "running"
	case "succeeded":
		if !httpsURL(data.Content.VideoURL) {
			return Task{}, errors.New("Seedance 任务成功但没有有效视频地址")
		}
		task.State = "succeeded"
		task.OutputURL = data.Content.VideoURL
	case "failed":
		task.State = "failed"
		task.Error = "Seedance 生成失败，请在供应商后台查看详情"
	case "cancelled":
		task.State = "cancelled"
		task.Error = "Seedance 任务已取消"
	case "expired":
		task.State = "expired"
		task.Error = "Seedance 任务已超时，请确认后再创建"
	default:
		return Task{}, errors.New("Seedance 返回未知任务状态")
	}
	return task, nil
}
func (c *Client) Create(ctx context.Context, token string, req Request) (Task, error) {
	b, e := makeBody(req)
	if e != nil {
		return Task{}, e
	}
	data, e := c.call(ctx, token, "POST", taskPath, b)
	if e != nil {
		return Task{}, e
	}
	if data.State == "" {
		return Task{ID: data.ID, State: "pending"}, nil
	} // official create is task ID only
	return normalize(data)
}
func (c *Client) Poll(ctx context.Context, token, id string) (Task, error) {
	if !taskID.MatchString(id) {
		return Task{}, errors.New("Seedance 任务 ID 无效")
	}
	data, e := c.call(ctx, token, "GET", taskPath+"/"+id, nil)
	if e != nil {
		return Task{}, e
	}
	if data.ID != id {
		return Task{}, errors.New("Seedance 未返回指定任务")
	}
	return normalize(data)
}
