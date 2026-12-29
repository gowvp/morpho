package studio

import (
	"context"
	"errors"
	"io"
	"time"
)

var ErrNotFound = errors.New("记录不存在")
var ErrConflict = errors.New("状态已变化，请刷新")
var ErrMissingKey = errors.New("供应商密钥未配置")

type Storer interface {
	ListAssets(context.Context) ([]Asset, error)
	GetAsset(context.Context, string) (Asset, error)
	CreateAsset(context.Context, Asset) error
	ListProviders(context.Context) ([]Provider, error)
	GetProvider(context.Context, string) (Provider, error)
	SaveProvider(context.Context, Provider) error
	ListJobs(context.Context) ([]Job, error)
	GetJob(context.Context, string) (Job, error)
	CreateJob(context.Context, Job) error
	UpdateJob(context.Context, Job, uint64) error
	CompleteJob(context.Context, Job, uint64, Asset) error
	DueJobs(context.Context, time.Time, int) ([]Job, error)
	RecoverSubmissions(context.Context) error
}
type BlobStore interface {
	Save(context.Context, string, string, io.Reader, bool, bool, string) (Asset, error)
	Open(context.Context, Asset) (io.ReadSeekCloser, error)
	Remove(context.Context, Asset) error
}
type SecretStore interface {
	Put(context.Context, string, string, bool) error
	Get(context.Context, string) (string, error)
}
type MediaInput struct {
	Role  string
	MIME  string
	Bytes []byte
	URL   string
}
type ProviderRequest struct {
	Model   string
	Request Request
	Media   []MediaInput
}
type Task struct {
	ID       string
	Status   string // running, succeeded, failed
	Progress int
	URL      string
	Bytes    []byte
	MIME     string
	Error    string // safe, user-readable
}
type Adapter interface {
	Operations() []Operation
	RequiresKey() bool
	DefaultBaseURL() string
	Validate(ProviderRequest) error
	Submit(context.Context, Provider, string, ProviderRequest) (Task, error)
	Poll(context.Context, Provider, string, string, Operation) (Task, error)
	Download(context.Context, Provider, string, string) (io.ReadCloser, error)
}

// Definite means provider explicitly rejected before accepting. Unknown
// network outcomes must never trigger an automatic repeat submission.
type SubmitError struct {
	Message  string
	Definite bool
}

func (e *SubmitError) Error() string { return e.Message }
