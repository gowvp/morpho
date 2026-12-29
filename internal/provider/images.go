package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"io"
	"net/http"
	"slices"
	"strings"
)

type Images struct{ HTTP *http.Client }

func (Images) Operations() []studio.Operation {
	return []studio.Operation{studio.ImageGenerate, studio.ImageEdit, studio.FaceSwap}
}
func (Images) RequiresKey() bool      { return true }
func (Images) DefaultBaseURL() string { return "https://api.openai.com/v1" }
func (Images) Validate(r studio.ProviderRequest) error {
	if !slices.Contains([]studio.Operation{studio.ImageGenerate, studio.ImageEdit, studio.FaceSwap}, r.Request.Operation) {
		return errors.New("当前图像接口不支持该操作")
	}
	if r.Request.Operation == studio.ImageEdit || r.Request.Operation == studio.FaceSwap {
		if len(r.Media) == 0 || len(r.Media) > 8 {
			return errors.New("请选择要编辑的图片")
		}
		for _, m := range r.Media {
			if m.URL != "" || !slices.Contains([]string{"image/png", "image/jpeg", "image/webp"}, m.MIME) || (r.Request.Operation == studio.ImageEdit && m.Role != "edit_image") || (r.Request.Operation == studio.FaceSwap && !slices.Contains([]string{"source_face", "target_face"}, m.Role)) {
				return errors.New("图像编辑仅接收本地PNG/JPEG/WebP图片")
			}
		}
	}
	if !slices.Contains([]string{"", "1:1", "16:9", "9:16"}, r.Request.Ratio) {
		return errors.New("图像模式仅支持方图、横图、竖图")
	}
	return nil
}
func (a Images) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	if e := a.Validate(r); e != nil {
		return studio.Task{}, &studio.SubmitError{Message: e.Error(), Definite: true}
	}
	size := "1024x1024"
	switch r.Request.Ratio {
	case "16:9":
		size = "1536x1024"
	case "9:16":
		size = "1024x1536"
	}
	hc := noRedirect(a.HTTP)
	hc.Transport = boundedTransport{hc.Transport}
	cli := openai.NewClient(option.WithAPIKey(key), option.WithBaseURL(strings.TrimRight(p.BaseURL, "/")+"/"), option.WithHTTPClient(hc), option.WithMaxRetries(0))
	var res *openai.ImagesResponse
	var err error
	if r.Request.Operation == studio.ImageGenerate {
		res, err = cli.Images.Generate(ctx, openai.ImageGenerateParams{Prompt: r.Request.Prompt, Model: openai.ImageModel(p.Model), Size: openai.ImageGenerateParamsSize(size), N: openai.Int(1)})
	} else {
		imgs := make([]io.Reader, 0, len(r.Media))
		for _, m := range r.Media {
			ext := strings.TrimPrefix(m.MIME, "image/")
			imgs = append(imgs, openai.File(bytes.NewReader(m.Bytes), "input."+ext, m.MIME))
		}
		prompt := r.Request.Prompt
		if r.Request.Operation == studio.FaceSwap {
			prompt = "Use the first authorized image as the facial identity reference. Edit the second authorized image, preserving its scene, pose and composition except the face. " + prompt
		}
		res, err = cli.Images.Edit(ctx, openai.ImageEditParams{Prompt: prompt, Model: openai.ImageModel(p.Model), Image: openai.ImageEditParamsImageUnion{OfFileArray: imgs}, Size: openai.ImageEditParamsSize(size), N: openai.Int(1)})
	}
	if err != nil {
		if x, ok := errors.AsType[*openai.Error](err); ok {
			return studio.Task{}, submitErr(x.StatusCode)
		}
		return studio.Task{}, errors.New("图像生成提交未确认")
	}
	if res == nil || len(res.Data) != 1 {
		return studio.Task{}, errors.New("图像生成响应缺少结果")
	}
	d := res.Data[0]
	if d.B64JSON != "" {
		b, e := base64.StdEncoding.DecodeString(d.B64JSON)
		if e != nil || len(b) == 0 || len(b) > 48<<20 {
			return studio.Task{}, errors.New("图像结果无效")
		}
		return studio.Task{Status: "succeeded", Bytes: b, Progress: 100}, nil
	}
	if d.URL != "" {
		return studio.Task{Status: "succeeded", URL: d.URL, Progress: 100}, nil
	}
	return studio.Task{}, errors.New("图像生成响应缺少文件")
}
func (Images) Poll(context.Context, studio.Provider, string, string, studio.Operation) (studio.Task, error) {
	return studio.Task{}, errors.New("图像生成不支持异步查询")
}
func (a Images) Download(ctx context.Context, p studio.Provider, key, raw string) (io.ReadCloser, error) {
	return download(ctx, a.HTTP, raw, "")
}
