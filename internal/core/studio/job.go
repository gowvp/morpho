package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

func (c *Core) transition(ctx context.Context, j Job, from uint64) (Job, error) {
	j.Revision = from + 1
	if e := c.store.UpdateJob(ctx, j, from); e != nil {
		return Job{}, e
	}
	return j, nil
}
func (c *Core) Step(ctx context.Context) error {
	c.stepMu.Lock()
	defer c.stepMu.Unlock()
	jobs, e := c.store.DueJobs(ctx, time.Now(), 2)
	if e != nil {
		return e
	}
	for _, j := range jobs {
		if e = ctx.Err(); e != nil {
			return e
		}
		if e = c.process(ctx, j); e != nil && !errors.Is(e, ErrConflict) {
			return e
		}
	}
	return nil
}
func (c *Core) process(ctx context.Context, job Job) error {
	j, e := c.store.GetJob(ctx, job.ID)
	if e != nil {
		return e
	}
	if j.Revision != job.Revision {
		return nil
	}
	p := Provider{ID: j.ProviderID, Name: j.ProviderName, Kind: j.ProviderKind, BaseURL: j.BaseURL, Model: j.Model}
	a := c.adapters[p.Kind]
	if a == nil {
		return c.deferJob(ctx, j, "供应商不可用")
	}
	var key string
	if a.RequiresKey() {
		key, e = c.keys.Get(ctx, p.ID)
		if e != nil || key == "" {
			return c.deferJob(ctx, j, "请重新配置供应商密钥")
		}
	}
	switch j.State {
	case Queued:
		req, e := c.materialize(ctx, p, j.Request, true)
		if e != nil {
			return c.fail(ctx, j, "本地素材不再可用")
		}
		if e = a.Validate(req); e != nil {
			return c.fail(ctx, j, "请求参数不合法")
		}
		// The successful durable transition is the only authorization to call
		// Submit. A second worker/resume sees Submitting and never resubmits.
		old := j.Revision
		j.State = Submitting
		j.Error = ""
		j, e = c.transition(ctx, j, old)
		if e != nil {
			return e
		}
		task, e := a.Submit(ctx, p, key, req)
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			} // startup recovery will set unknown
			if f, ok := errors.AsType[*SubmitError](e); ok && f.Definite {
				return c.fail(ctx, j, safe(f.Message, "供应商已拒绝本次提交"))
			}
			return c.unknown(ctx, j)
		}
		return c.acceptTask(ctx, p, a, key, j, task)
	case Running:
		if j.ExternalID == "" {
			return c.unknown(ctx, j)
		}
		task, e := a.Poll(ctx, p, key, j.ExternalID, j.Request.Operation)
		if e != nil {
			return c.deferJob(ctx, j, "状态查询失败，保留原任务重试")
		}
		if task.ID != "" && task.ID != j.ExternalID {
			return c.deferJob(ctx, j, "供应商返回的任务编号不一致")
		}
		return c.acceptTask(ctx, p, a, key, j, task)
	case Downloading:
		return c.download(ctx, p, a, key, j)
	}
	return nil
}
func safe(s, fallback string) string {
	if strings.TrimSpace(s) == "" || len(s) > 512 {
		return fallback
	}
	// Provider adapters must return sanitized fixed diagnostics. Never include
	// raw HTTP responses, signed URLs, credentials or request bodies.
	return s
}
func (c *Core) deferJob(ctx context.Context, j Job, msg string) error {
	rev := j.Revision
	j.Error = msg
	j.NextCheckAt = time.Now().Add(5 * time.Second)
	_, e := c.transition(ctx, j, rev)
	return e
}
func (c *Core) fail(ctx context.Context, j Job, msg string) error {
	rev := j.Revision
	j.State = Failed
	j.Error = msg
	_, e := c.transition(ctx, j, rev)
	return e
}
func (c *Core) unknown(ctx context.Context, j Job) error {
	rev := j.Revision
	j.State = Unknown
	j.Error = "提交结果未确认；为避免重复扣费，不自动再次提交"
	_, e := c.transition(ctx, j, rev)
	return e
}
func (c *Core) acceptTask(ctx context.Context, p Provider, a Adapter, key string, j Job, t Task) error {
	old := j.Revision
	if t.ID != "" {
		if len(t.ID) > 256 {
			return c.unknown(ctx, j)
		}
		if j.ExternalID != "" && j.ExternalID != t.ID {
			return c.deferJob(ctx, j, "供应商返回的任务编号不一致")
		}
		j.ExternalID = t.ID
	}
	j.Progress = min(100, max(0, t.Progress))
	j.Error = ""
	switch t.Status {
	case "running", "pending":
		if j.ExternalID == "" {
			return c.unknown(ctx, j)
		}
		j.State = Running
		j.NextCheckAt = time.Now().Add(2 * time.Second)
		_, e := c.transition(ctx, j, old)
		return e
	case "unknown":
		j.State = Unknown
		j.Error = "原任务结果已无法查询，不自动重新生成"
		_, e := c.transition(ctx, j, old)
		return e
	case "failed":
		return c.fail(ctx, j, safe(t.Error, "供应商生成失败"))
	case "succeeded":
		if t.URL != "" {
			if !validMediaURL(t.URL) {
				return c.fail(ctx, j, "供应商返回无效媒体地址")
			}
			j.ResultURL = t.URL
			j.State = Downloading
			j.NextCheckAt = time.Now()
			j, e := c.transition(ctx, j, old)
			if e != nil {
				return e
			}
			return c.download(ctx, p, a, key, j)
		}
		if len(t.Bytes) > 0 {
			// Synchronous image APIs can return media bytes, but not a retrievable
			// external job ID. Persist before marking success; never repeat billing
			// if the file cannot be written.
			if e := c.finish(ctx, j, bytes.NewReader(t.Bytes)); e != nil {
				if errors.Is(e, ErrConflict) {
					return e
				}
				return c.unknown(ctx, j)
			}
			return nil
		}
		if j.ExternalID == "" {
			return c.unknown(ctx, j)
		}
		j.State = Running
		return c.deferJob(ctx, j, "供应商已完成但未返回可下载文件")
	default:
		if j.ExternalID == "" {
			return c.unknown(ctx, j)
		}
		j.State = Running
		return c.deferJob(ctx, j, "供应商状态未知，保留原任务")
	}
}
func (c *Core) download(ctx context.Context, p Provider, a Adapter, key string, j Job) error {
	if !validMediaURL(j.ResultURL) {
		return c.downloadFailed(ctx, j)
	}
	r, e := a.Download(ctx, p, key, j.ResultURL)
	if e != nil {
		return c.downloadFailed(ctx, j)
	}
	defer r.Close()
	if e = c.finish(ctx, j, r); e != nil {
		if errors.Is(e, ErrConflict) {
			return e
		}
		return c.downloadFailed(ctx, j)
	}
	return nil
}
func (c *Core) downloadFailed(ctx context.Context, j Job) error {
	rev := j.Revision
	j.State = DownloadFailed
	j.Error = "下载或媒体校验失败；重试只下载原任务，不重新生成"
	_, e := c.transition(ctx, j, rev)
	return e
}
func (c *Core) finish(ctx context.Context, j Job, r io.Reader) error {
	// Output identity is stable over download retries.
	asset, e := c.blobs.Save(ctx, j.ID, "生成结果", r, true, j.Mock, j.ID)
	if e != nil {
		return e
	}
	if strings.Contains(string(j.Request.Operation), "_video") && !strings.HasPrefix(asset.MIME, "video/") || !strings.Contains(string(j.Request.Operation), "_video") && !strings.HasPrefix(asset.MIME, "image/") {
		_ = c.blobs.Remove(ctx, asset)
		return errors.New("供应商输出媒体类型与请求不符")
	}
	old := j.Revision
	j.Revision++
	j.State = Succeeded
	j.Progress = 100
	j.ResultAssetID = asset.ID
	j.Error = ""
	// Don't delete a file on conflict: an already completed concurrent
	// transaction may refer to this exact deterministic output asset.
	return c.store.CompleteJob(ctx, j, old, asset)
}
func (c *Core) StopJob(ctx context.Context, id string) (Job, error) {
	j, e := c.store.GetJob(ctx, id)
	if e != nil {
		return Job{}, e
	}
	rev := j.Revision
	switch j.State {
	case Queued:
		j.State = Cancelled
		j.Error = ""
	case Running, Downloading:
		j.State = Paused
		j.Error = "仅停止本地轮询，不代表供应商已停止生成"
	case Cancelled, Paused:
		return j, nil
	case Submitting:
		return Job{}, errors.New("正向供应商提交，请等待确认")
	default:
		return Job{}, ErrConflict
	}
	return c.transition(ctx, j, rev)
}
func (c *Core) ResumeJob(ctx context.Context, id string) (Job, error) {
	j, e := c.store.GetJob(ctx, id)
	if e != nil {
		return Job{}, e
	}
	if j.State != Paused && j.State != DownloadFailed {
		return Job{}, ErrConflict
	}
	old := j.Revision
	if j.State == DownloadFailed && j.ExternalID != "" {
		j.State = Running
	} else if j.ResultURL != "" {
		j.State = Downloading
	} else if j.ExternalID != "" {
		j.State = Running
	} else {
		return Job{}, errors.New("没有原始任务编号，无法恢复")
	}
	j.NextCheckAt = time.Now()
	j.Error = ""
	j, e = c.transition(ctx, j, old)
	if e == nil {
		c.notify()
	}
	return j, e
}

type RetryInput struct {
	ConfirmCharge   bool `json:"confirmCharge"`
	AuthorizedMedia bool `json:"authorizedMedia"`
	AuthorizedFaces bool `json:"authorizedFaces"`
	ConfirmUnknown  bool `json:"confirmUnknown"`
}

func (c *Core) RetryJob(ctx context.Context, id string, in RetryInput) (Job, error) {
	j, e := c.store.GetJob(ctx, id)
	if e != nil {
		return Job{}, e
	}
	switch j.State {
	case Failed, Cancelled:
	case Unknown:
		if !in.ConfirmUnknown {
			return Job{}, errors.New("请先确认原提交可能已扣费，是否新建任务")
		}
	default:
		return Job{}, errors.New("该状态应恢复原任务而不是重新生成")
	}
	p, e := c.store.GetProvider(ctx, j.ProviderID)
	if e != nil {
		return Job{}, e
	}
	if p.Kind != j.ProviderKind || p.BaseURL != j.BaseURL || p.Model != j.Model {
		return Job{}, fmt.Errorf("供应商或模型已变化，请新建任务")
	}
	return c.createJob(ctx, CreateJobInput{ProviderID: j.ProviderID, Request: j.Request, ConfirmCharge: in.ConfirmCharge, AuthorizedMedia: in.AuthorizedMedia, AuthorizedFaces: in.AuthorizedFaces}, j.ID)
}
