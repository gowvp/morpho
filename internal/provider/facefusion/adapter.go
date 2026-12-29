// Package facefusion enables a locally installed, explicitly authorized
// FaceFusion command only when a network-isolated process wrapper is available.
// No engine, checkpoints or model files are downloaded or redistributed.
package facefusion

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ixugo/aigc-studio/internal/core/studio"
)

const maxImage = 32 << 20
const maxPixels = 36_000_000

type Adapter struct {
	executable string
	mu         sync.Mutex
}

var _ studio.Adapter = (*Adapter)(nil)

// New only discovers a user-installed command from PATH. The caller must
// require explicit local opt-in before constructing or registering this adapter.
func New(ctx context.Context) (*Adapter, error) {
	path, e := exec.LookPath("facefusion")
	if e != nil {
		return nil, errors.New("未找到用户安装的 facefusion 命令")
	}
	path, e = filepath.Abs(path)
	if e != nil {
		return nil, errors.New("FaceFusion 路径无效")
	}
	path, e = filepath.EvalSymlinks(path)
	if e != nil {
		return nil, errors.New("FaceFusion 路径无效")
	}
	dir, e := os.MkdirTemp("", "aigc-facefusion-probe-")
	if e != nil {
		return nil, errors.New("FaceFusion 临时目录创建失败")
	}
	defer os.RemoveAll(dir)
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd, e := isolatedCommand(probe, path, []string{"headless-run", "--help"})
	if e != nil {
		return nil, e
	}
	cmd.Dir = dir
	cmd.Env = environment(dir)
	var out cappedWriter
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if e = cmd.Run(); e != nil {
		return nil, errors.New("FaceFusion 离线能力检测失败，请检查已安装版本及本地模型")
	}
	help := out.buf.String()
	for _, flag := range []string{"headless-run", "--jobs-path", "--temp-path", "--processors", "face_swapper", "-s", "-t", "-o"} {
		if !strings.Contains(help, flag) {
			return nil, errors.New("当前FaceFusion命令未提供已核实的headless参数")
		}
	}
	return &Adapter{executable: path}, nil
}

type cappedWriter struct{ buf bytes.Buffer }

func (w *cappedWriter) Write(p []byte) (int, error) {
	const max = 128 << 10
	n := min(len(p), max-w.buf.Len())
	if n > 0 {
		_, _ = w.buf.Write(p[:n])
	}
	return len(p), nil
}
func environment(dir string) []string {
	// Only the installed runtime's normal path/home settings; do not inherit
	// provider credentials, proxy, injection variables, or unrelated tokens.
	var env []string
	for _, k := range []string{"HOME", "PATH", "LANG", "LC_ALL", "USER", "LOGNAME", "SYSTEMROOT"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return append(env, "TMPDIR="+dir, "TMP="+dir, "TEMP="+dir)
}
func (*Adapter) Operations() []studio.Operation { return []studio.Operation{studio.FaceSwap} }
func (*Adapter) RequiresKey() bool              { return false }
func (*Adapter) DefaultBaseURL() string         { return "" }
func (*Adapter) ValidateProvider(p studio.Provider) error {
	if p.BaseURL != "" {
		return errors.New("FaceFusion本地引擎不使用远程地址")
	}
	if p.Model != "" && p.Model != "facefusion-local" {
		return errors.New("FaceFusion使用本机已安装模型配置，不支持远程模型ID")
	}
	return nil
}
func (*Adapter) Validate(r studio.ProviderRequest) error {
	if r.Request.Operation != studio.FaceSwap || len(r.Media) != 2 || r.Media[0].Role != "source_face" || r.Media[1].Role != "target_face" {
		return errors.New("授权换脸需要源人脸及目标图片")
	}
	for _, m := range r.Media {
		if m.URL != "" || !slices.Contains([]string{"image/jpeg", "image/png"}, m.MIME) {
			return errors.New("FaceFusion当前仅支持授权的本地JPEG/PNG图片")
		}
		// Core passes metadata-only before materializing the queued job.
		if len(m.Bytes) > 0 {
			if len(m.Bytes) > maxImage || !validImage(m.Bytes, m.MIME, false) {
				return errors.New("本地图片损坏或超出大小限制")
			}
		}
	}
	return nil
}
func validImage(data []byte, mime string, full bool) bool {
	cfg, f, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8000 || cfg.Height > 8000 || int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return false
	}
	if "image/"+f != mime {
		return false
	}
	if full {
		_, _, e = image.Decode(bytes.NewReader(data))
		return e == nil
	}
	return true
}
func safeExt(mime string) string {
	if mime == "image/jpeg" {
		return ".jpg"
	}
	return ".png"
}
func failure(message string) error { return &studio.SubmitError{Message: message, Definite: true} }
func (a *Adapter) Submit(ctx context.Context, p studio.Provider, key string, r studio.ProviderRequest) (studio.Task, error) {
	if a.executable == "" {
		return studio.Task{}, failure("FaceFusion尚未通过离线能力检测")
	}
	if e := a.ValidateProvider(p); e != nil {
		return studio.Task{}, failure(e.Error())
	}
	if key != "" {
		return studio.Task{}, failure("FaceFusion本地引擎不接受API密钥")
	}
	if e := a.Validate(r); e != nil {
		return studio.Task{}, failure(e.Error())
	}
	if !a.mu.TryLock() {
		return studio.Task{}, failure("FaceFusion当前正在处理另一任务")
	}
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return studio.Task{}, ctx.Err()
	}
	dir, e := os.MkdirTemp("", "aigc-facefusion-job-")
	if e != nil {
		return studio.Task{}, failure("创建FaceFusion临时目录失败")
	}
	defer os.RemoveAll(dir)
	jobs, temp := filepath.Join(dir, "jobs"), filepath.Join(dir, "temp")
	for _, p := range []string{jobs, temp} {
		if e = os.Mkdir(p, 0700); e != nil {
			return studio.Task{}, failure("创建FaceFusion私有任务目录失败")
		}
	}
	paths := make([]string, 2)
	for i, m := range r.Media {
		if len(m.Bytes) == 0 || !validImage(m.Bytes, m.MIME, true) {
			return studio.Task{}, failure("本地授权图片读取失败")
		}
		name := "source"
		if i == 1 {
			name = "target"
		}
		paths[i] = filepath.Join(dir, name+safeExt(m.MIME))
		if e = os.WriteFile(paths[i], m.Bytes, 0600); e != nil {
			return studio.Task{}, failure("写入FaceFusion私有素材失败")
		}
	}
	output := filepath.Join(dir, "output.png")
	run, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd, e := isolatedCommand(run, a.executable, []string{"headless-run", "--jobs-path", jobs, "--processors", "face_swapper", "-s", paths[0], "-t", paths[1], "-o", output, "--temp-path", temp})
	if e != nil {
		return studio.Task{}, failure("FaceFusion离线沙箱不可用")
	}
	cmd.Dir = dir
	cmd.Env = environment(temp)
	// Never expose command output: it can contain private filesystem paths.
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if e = cmd.Run(); e != nil {
		if ctx.Err() != nil {
			return studio.Task{}, ctx.Err()
		}
		return studio.Task{}, failure("FaceFusion离线生成失败，请确认已安装并授权所需本地模型")
	}
	st, e := os.Lstat(output)
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxImage {
		return studio.Task{}, failure("FaceFusion未生成有效输出图片")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return studio.Task{}, failure("FaceFusion输出目录无效")
	}
	defer root.Close()
	f, e := root.Open("output.png")
	if e != nil {
		return studio.Task{}, failure("FaceFusion输出无法读取")
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, maxImage+1))
	if e != nil || len(raw) > maxImage || !validImage(raw, "image/png", true) {
		return studio.Task{}, failure("FaceFusion输出损坏或格式不正确")
	}
	return studio.Task{Status: "succeeded", Bytes: raw, MIME: "image/png", Progress: 100}, nil
}
func (*Adapter) Poll(context.Context, studio.Provider, string, string, studio.Operation) (studio.Task, error) {
	return studio.Task{}, errors.New("FaceFusion本地同步任务没有异步查询接口")
}
func (*Adapter) Download(context.Context, studio.Provider, string, string) (io.ReadCloser, error) {
	return nil, errors.New("FaceFusion本地结果不通过远程地址下载")
}
