package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"uuid"
)

type Core struct {
	store    Storer
	blobs    BlobStore
	keys     SecretStore
	adapters map[string]Adapter
	stepMu   sync.Mutex
	wake     chan struct{}
	interval time.Duration
}

func New(store Storer, blobs BlobStore, keys SecretStore, adapters map[string]Adapter) *Core {
	return &Core{store: store, blobs: blobs, keys: keys, adapters: adapters, wake: make(chan struct{}, 1), interval: 2 * time.Second}
}
func (c *Core) ListAssets(ctx context.Context) ([]Asset, error)    { return c.store.ListAssets(ctx) }
func (c *Core) ListJobs(ctx context.Context) ([]Job, error)        { return c.store.ListJobs(ctx) }
func (c *Core) GetJob(ctx context.Context, id string) (Job, error) { return c.store.GetJob(ctx, id) }
func (c *Core) Import(ctx context.Context, name string, r io.Reader) (Asset, error) {
	asset, e := c.blobs.Save(ctx, uuid.New().String(), name, r, false, false, "")
	if e != nil {
		return Asset{}, e
	}
	if e = c.store.CreateAsset(ctx, asset); e != nil {
		_ = c.blobs.Remove(ctx, asset)
		return Asset{}, e
	}
	return asset, nil
}
func (c *Core) OpenAsset(ctx context.Context, id string) (Asset, io.ReadSeekCloser, error) {
	asset, e := c.store.GetAsset(ctx, id)
	if e != nil {
		return Asset{}, nil, e
	}
	r, e := c.blobs.Open(ctx, asset)
	return asset, r, e
}
func (c *Core) ListProviders(ctx context.Context) ([]ProviderView, error) {
	providers, e := c.store.ListProviders(ctx)
	if e != nil {
		return nil, e
	}
	out := make([]ProviderView, 0, len(providers))
	for _, p := range providers {
		out = append(out, c.view(ctx, p))
	}
	return out, nil
}
func (c *Core) view(ctx context.Context, p Provider) ProviderView {
	a := c.adapters[p.Kind]
	v := ProviderView{Provider: p}
	if a != nil {
		v.Operations = a.Operations()
		v.RequiresCredential = a.RequiresKey()
		if !a.RequiresKey() {
			v.CredentialReady = true
		} else {
			k, e := c.keys.Get(ctx, p.ID)
			v.CredentialReady = e == nil && k != ""
		}
	}
	return v
}
func validBase(v string) bool {
	u, e := url.Parse(v)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}
func (c *Core) SaveProvider(ctx context.Context, in ProviderInput) (ProviderView, error) {
	a := c.adapters[in.Kind]
	if a == nil {
		return ProviderView{}, errors.New("未知供应商类型")
	}
	if in.ID == "" {
		in.ID = uuid.New().String()
	} else {
		old, e := c.store.GetProvider(ctx, in.ID)
		if e != nil {
			return ProviderView{}, e
		}
		if old.Kind != in.Kind {
			return ProviderView{}, errors.New("供应商类型不能修改，请新建")
		}
	}
	name, model, base := strings.TrimSpace(in.Name), strings.TrimSpace(in.Model), strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if name == "" || len(name) > 100 || len(model) > 200 || len(in.APIKey) > 4096 {
		return ProviderView{}, errors.New("供应商配置无效")
	}
	if base == "" {
		base = a.DefaultBaseURL()
	}
	if a.RequiresKey() && (model == "" || !validBase(base)) {
		return ProviderView{}, errors.New("须配置模型和合法 HTTPS 供应商地址")
	}
	if in.Kind == "mock" {
		base = ""
		model = "local-fixture"
		in.APIKey = ""
	}
	// Never reassign an existing credential to a different origin. Require a
	// new provider entry when changing base URL; prior jobs retain exact endpoint.
	if old, e := c.store.GetProvider(ctx, in.ID); e == nil && old.BaseURL != base {
		return ProviderView{}, errors.New("更改供应商地址请新建配置，避免密钥发送至新地址")
	}
	p := Provider{ID: in.ID, Name: name, Kind: in.Kind, BaseURL: base, Model: model, Enabled: in.Enabled}
	if checker, ok := a.(interface{ ValidateProvider(Provider) error }); ok {
		if e := checker.ValidateProvider(p); e != nil {
			return ProviderView{}, e
		}
	}
	if in.APIKey != "" {
		if e := c.keys.Put(ctx, p.ID, in.APIKey, in.SaveKey); e != nil {
			return ProviderView{}, e
		}
	}
	if e := c.store.SaveProvider(ctx, p); e != nil {
		return ProviderView{}, e
	}
	p, e := c.store.GetProvider(ctx, p.ID)
	if e != nil {
		return ProviderView{}, e
	}
	c.notify()
	return c.view(ctx, p), nil
}
func (c *Core) SeedProviders(ctx context.Context) error {
	// Known options, no paid endpoint is selected automatically. A new real
	// provider needs model and user's explicit key. Only the demo starts enabled.
	defaults := []Provider{{ID: "demo", Name: "本地演示", Kind: "mock", Model: "local-fixture", Enabled: true}}
	for _, p := range defaults {
		if _, e := c.store.GetProvider(ctx, p.ID); errors.Is(e, ErrNotFound) {
			if e = c.store.SaveProvider(ctx, p); e != nil {
				return e
			}
		} else if e != nil {
			return e
		}
	}
	return nil
}
func (c *Core) CreateJob(ctx context.Context, in CreateJobInput) (Job, error) {
	return c.createJob(ctx, in, "")
}
func (c *Core) createJob(ctx context.Context, in CreateJobInput, retryOf string) (Job, error) {
	p, e := c.store.GetProvider(ctx, in.ProviderID)
	if e != nil {
		return Job{}, e
	}
	if !p.Enabled {
		return Job{}, errors.New("供应商未启用")
	}
	a := c.adapters[p.Kind]
	if a == nil {
		return Job{}, errors.New("供应商不可用")
	}
	if a.RequiresKey() {
		if !in.ConfirmCharge {
			return Job{}, errors.New("请确认本次可能产生费用")
		}
		k, e := c.keys.Get(ctx, p.ID)
		if e != nil || k == "" {
			return Job{}, ErrMissingKey
		}
	}
	if len(in.Request.Media) > 0 && !in.AuthorizedMedia {
		return Job{}, errors.New("请确认拥有素材使用及上传授权")
	}
	if in.Request.Operation == FaceSwap && !in.AuthorizedFaces {
		return Job{}, errors.New("请确认两张人脸均获授权")
	}
	if e = c.validate(ctx, p, in.Request); e != nil {
		return Job{}, e
	}
	j := Job{ID: uuid.New().String(), ProviderID: p.ID, ProviderName: p.Name, ProviderKind: p.Kind, BaseURL: p.BaseURL, Model: p.Model, Request: in.Request, State: Queued, Mock: p.Kind == "mock", Revision: 1, RetryOf: retryOf, NextCheckAt: time.Now()}
	if e = c.store.CreateJob(ctx, j); e != nil {
		return Job{}, e
	}
	c.notify()
	return c.store.GetJob(ctx, j.ID)
}
func (c *Core) validate(ctx context.Context, p Provider, r Request) error {
	a := c.adapters[p.Kind]
	if !slices.Contains(a.Operations(), r.Operation) {
		return errors.New("当前供应商/模型不支持此功能")
	}
	if len(strings.TrimSpace(r.Prompt)) == 0 || len(r.Prompt) > 20000 || len(r.Media) > 8 {
		return errors.New("提示词或素材数量无效")
	}
	if r.Duration < 0 || r.Duration > 30 {
		return errors.New("时长无效")
	}
	if r.Ratio != "" && !slices.Contains([]string{"16:9", "9:16", "1:1", "4:3", "3:4", "3:2", "2:3", "21:9", "adaptive"}, r.Ratio) {
		return errors.New("画面比例无效")
	}
	localCount := 0
	for _, m := range r.Media {
		if (m.AssetID == "") == (m.URL == "") {
			return errors.New("每个素材须选择本地文件或授权HTTPS URL")
		}
		if !slices.Contains([]string{"first_frame", "last_frame", "reference_image", "reference_video", "reference_audio", "source_face", "target_face", "edit_image"}, m.Role) {
			return errors.New("素材角色无效")
		}
		if m.AssetID != "" {
			asset, e := c.store.GetAsset(ctx, m.AssetID)
			if e != nil {
				return e
			}
			if asset.Bytes <= 0 {
				return errors.New("素材无效")
			}
			localCount++
		}
		if m.URL != "" && !validMediaURL(m.URL) {
			return errors.New("素材 URL 必须为 HTTPS")
		}
	}
	switch r.Operation {
	case TextToVideo, ImageGenerate:
		if len(r.Media) != 0 {
			return errors.New("纯文本模式不接受素材")
		}
	case ImageToVideo, ReferenceToVideo, ImageEdit:
		if len(r.Media) == 0 {
			return errors.New("请选择素材")
		}
	case FaceSwap:
		if localCount != 2 || len(r.Media) != 2 || r.Media[0].Role != "source_face" || r.Media[1].Role != "target_face" {
			return errors.New("授权换脸需要源人脸和目标图片")
		}
	}
	// provider validates mode/model parameters before any remote request.
	req, e := c.materialize(ctx, p, r, false)
	if e != nil {
		return e
	}
	return a.Validate(req)
}
func validMediaURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Fragment == ""
}
func (c *Core) materialize(ctx context.Context, p Provider, r Request, load bool) (ProviderRequest, error) {
	req := ProviderRequest{Model: p.Model, Request: r}
	var total int64
	for _, m := range r.Media {
		v := MediaInput{Role: m.Role, URL: m.URL}
		if m.AssetID != "" {
			asset, e := c.store.GetAsset(ctx, m.AssetID)
			if e != nil {
				return req, e
			}
			v.MIME = asset.MIME
			total += asset.Bytes
			if total > 64<<20 {
				return req, errors.New("本地上传素材总量超过64MiB")
			}
			if load {
				reader, e := c.blobs.Open(ctx, asset)
				if e != nil {
					return req, e
				}
				v.Bytes, e = io.ReadAll(io.LimitReader(reader, (64<<20)+1))
				reader.Close()
				if e != nil || int64(len(v.Bytes)) != asset.Bytes || sha256String(v.Bytes) != asset.SHA256 {
					return req, errors.New("素材读取失败或已变化")
				}
			}
		}
		req.Media = append(req.Media, v)
	}
	return req, nil
}
func (c *Core) notify() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
func (c *Core) Run(ctx context.Context) error {
	if e := c.store.RecoverSubmissions(ctx); e != nil {
		return e
	}
	tick := time.NewTicker(c.interval)
	defer tick.Stop()
	for {
		if e := c.Step(ctx); e != nil && ctx.Err() == nil {
			// No charged submission is repeated after ambiguous DB/IO failure.
			_ = c.store.RecoverSubmissions(ctx)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Second):
			}
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		case <-c.wake:
		}
	}
}

func sha256String(b []byte) string {
	a := sha256.Sum256(b)
	return hex.EncodeToString(a[:])
}

type ProviderKind struct {
	Kind               string      `json:"kind"`
	Operations         []Operation `json:"operations"`
	DefaultBaseURL     string      `json:"defaultBaseUrl"`
	RequiresCredential bool        `json:"requiresCredential"`
}

func (c *Core) Catalog() []ProviderKind {
	out := make([]ProviderKind, 0, len(c.adapters))
	for k, a := range c.adapters {
		out = append(out, ProviderKind{k, a.Operations(), a.DefaultBaseURL(), a.RequiresKey()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}
