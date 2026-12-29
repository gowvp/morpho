package studioapi

import (
	"encoding/json/v2"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/goddd/pkg/reason"
	"github.com/ixugo/goddd/pkg/web"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

type API struct{ core *studio.Core }

func New(core *studio.Core) http.Handler {
	a := API{core}
	r := gin.New()
	r.Use(gin.CustomRecovery(func(c *gin.Context, _ any) { c.AbortWithStatusJSON(500, gin.H{"msg": "本地服务异常"}) }))
	r.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		// API only mounted in native asset middleware / explicit local tests.
		origin := c.GetHeader("Origin")
		if origin != "" {
			u, e := url.Parse(origin)
			if e != nil || u.Host != c.Request.Host {
				c.AbortWithStatusJSON(403, gin.H{"msg": "拒绝跨站请求"})
				return
			}
		}
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" {
			c.AbortWithStatusJSON(403, gin.H{"msg": "拒绝跨站请求"})
			return
		}
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" && c.GetHeader("X-AIGC-Studio") != "1" {
			c.AbortWithStatusJSON(403, gin.H{"msg": "缺少本地操作授权头"})
			return
		}
		c.Next()
	})
	g := r.Group("/api/v1")
	g.GET("/catalog", web.WrapH(func(c *gin.Context, _ *struct{}) ([]studio.ProviderKind, error) { return core.Catalog(), nil }))
	g.GET("/providers", web.WrapH(func(c *gin.Context, _ *struct{}) ([]studio.ProviderView, error) {
		v, e := core.ListProviders(c.Request.Context())
		return v, safeError(e)
	}))
	g.POST("/providers", body(func(c *gin.Context, in studio.ProviderInput) (studio.ProviderView, error) {
		return core.SaveProvider(c.Request.Context(), in)
	}))
	g.GET("/assets", web.WrapH(func(c *gin.Context, _ *struct{}) ([]studio.Asset, error) {
		v, e := core.ListAssets(c.Request.Context())
		return v, safeError(e)
	}))
	g.POST("/assets", a.importAsset)
	g.GET("/assets/:id/content", a.asset)
	g.HEAD("/assets/:id/content", a.asset)
	g.GET("/jobs", web.WrapH(func(c *gin.Context, _ *struct{}) ([]studio.Job, error) {
		v, e := core.ListJobs(c.Request.Context())
		return v, safeError(e)
	}))
	g.POST("/jobs", body(func(c *gin.Context, in studio.CreateJobInput) (studio.Job, error) {
		return core.CreateJob(c.Request.Context(), in)
	}))
	g.GET("/jobs/:id", web.WrapH(func(c *gin.Context, _ *struct{}) (studio.Job, error) {
		j, e := core.GetJob(c.Request.Context(), c.Param("id"))
		return j, safeError(e)
	}))
	g.POST("/jobs/:id/stop", body(func(c *gin.Context, _ struct{}) (studio.Job, error) {
		return core.StopJob(c.Request.Context(), c.Param("id"))
	}))
	g.POST("/jobs/:id/resume", body(func(c *gin.Context, _ struct{}) (studio.Job, error) {
		return core.ResumeJob(c.Request.Context(), c.Param("id"))
	}))
	g.POST("/jobs/:id/retry", body(func(c *gin.Context, in studio.RetryInput) (studio.Job, error) {
		return core.RetryJob(c.Request.Context(), c.Param("id"), in)
	}))
	r.NoRoute(func(c *gin.Context) { c.JSON(404, gin.H{"msg": "接口不存在"}) })
	return r
}
func safeError(e error) error {
	if e == nil {
		return nil
	}
	if errors.Is(e, studio.ErrNotFound) {
		return reason.ErrNotFound.WithMsg("记录不存在")
	}
	if errors.Is(e, studio.ErrConflict) {
		return reason.ErrBadRequest.WithMsg("状态已变化，请刷新")
	}
	// Only clean Chinese domain messages are surfaced; database/IO/provider raw
	// error strings, request payloads, URL credentials and token values are hidden.
	s := e.Error()
	hasHan := false
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			hasHan = true
		}
	}
	if hasHan && len(s) < 300 && !strings.ContainsAny(s, "\r\n/\\@?=&\"") {
		return reason.ErrBadRequest.WithMsg(s)
	}
	return reason.ErrBadRequest.WithMsg("本地操作失败，请检查配置")
}
func body[I any, O any](fn func(*gin.Context, I) (O, error)) gin.HandlerFunc {
	return web.WrapH(func(c *gin.Context, _ *struct{}) (O, error) {
		var in I
		var zero O
		if mt, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type")); mt != "application/json" {
			return zero, reason.ErrBadRequest.WithMsg("需要JSON请求")
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		raw, e := io.ReadAll(c.Request.Body)
		if e != nil || json.Unmarshal(raw, &in, json.RejectUnknownMembers(true)) != nil {
			return zero, reason.ErrBadRequest.WithMsg("请求格式无效")
		}
		out, e := fn(c, in)
		return out, safeError(e)
	})
}
func (a API) importAsset(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, (256<<20)+(1<<20))
	r, e := c.Request.MultipartReader()
	if e != nil {
		web.Fail(c, reason.ErrBadRequest.WithMsg("需要素材文件"))
		return
	}
	// Exactly one named file; no untrusted metadata fields.
	p, e := r.NextPart()
	if e != nil || p.FormName() != "file" || p.FileName() == "" {
		web.Fail(c, reason.ErrBadRequest.WithMsg("请选择素材文件"))
		return
	}
	defer p.Close()
	asset, e := a.core.Import(c.Request.Context(), p.FileName(), &singlePart{part: p, reader: r})
	if e != nil {
		web.Fail(c, safeError(e))
		return
	}
	web.Success(c, asset)
}
func (a API) asset(c *gin.Context) {
	asset, r, e := a.core.OpenAsset(c.Request.Context(), c.Param("id"))
	if e != nil {
		web.Fail(c, safeError(e))
		return
	}
	defer r.Close()
	c.Header("Content-Type", asset.MIME)
	disposition := "inline"
	if c.Query("download") == "1" {
		disposition = "attachment"
	}
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": asset.Name}))
	http.ServeContent(c.Writer, c.Request, asset.Name, asset.CreatedAt, r)
}

// Validate the entire multipart envelope before the blob store commits a file.
// Core reads through EOF; another part or malformed trailer is an error.
type singlePart struct {
	part   *multipart.Part
	reader *multipart.Reader
	done   bool
}

func (r *singlePart) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	n, e := r.part.Read(p)
	if e == io.EOF {
		r.done = true
		next, ne := r.reader.NextPart()
		if next != nil {
			_ = next.Close()
		}
		if ne != io.EOF {
			return n, errors.New("每次请求只接受一个文件")
		}
	}
	return n, e
}
