// Package desktop adapts native file dialogues to the studio domain.
// It exposes no API that reads an arbitrary renderer-supplied path.
package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"uuid"

	"github.com/ixugo/aigc-studio/internal/core/studio"
)

const maxFiles = 32
const maxAssetBytes int64 = 256 << 20

var ErrCancelled = errors.New("已取消保存")

// AssetLibrary is the narrow, caller-owned port fulfilled by studio.Core.
type AssetLibrary interface {
	Import(context.Context, string, io.Reader) (studio.Asset, error)
	OpenAsset(context.Context, string) (studio.Asset, io.ReadSeekCloser, error)
}

// FilePicker is implemented by the native Wails system dialogue adapter.
// Its paths are obtained by asking the user, not supplied by the WebView.
type FilePicker interface {
	ChooseFiles() ([]string, error)
	ChooseSave(string, string) (string, error)
}

type Service struct {
	library AssetLibrary
	picker  FilePicker
	dataDir string
	ctx     context.Context
	cancel  context.CancelFunc
	busy    sync.Mutex
}

func NewService(library AssetLibrary, picker FilePicker, dataDir string) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{library: library, picker: picker, dataDir: dataDir, ctx: ctx, cancel: cancel}
}

// ImportFiles prompts for files and imports only the explicitly selected
// regular files. Cancellation succeeds with an empty list; partial failure
// preserves completed imports and returns their count in a safe error.
func (s *Service) ImportFiles() ([]studio.Asset, error) {
	results := []studio.Asset{}
	if !s.busy.TryLock() {
		return results, errors.New("请先完成当前文件操作")
	}
	defer s.busy.Unlock()
	if err := s.ctx.Err(); err != nil {
		return results, err
	}
	paths, err := s.picker.ChooseFiles()
	if err != nil {
		return results, errors.New("无法打开系统文件选择框")
	}
	if len(paths) > maxFiles {
		return results, fmt.Errorf("一次最多导入 %d 个素材", maxFiles)
	}
	if len(paths) == 0 {
		return results, nil
	}
	var failures []error
	for _, path := range paths {
		if err := s.ctx.Err(); err != nil {
			failures = append(failures, err)
			break
		}
		asset, err := s.importSelected(path)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s：%w", safeName(filepath.Base(path)), err))
			continue
		}
		results = append(results, asset)
	}
	if len(failures) > 0 {
		return results, fmt.Errorf("已导入 %d 个素材，%d 个未完成：%w", len(results), len(failures), errors.Join(failures...))
	}
	return results, nil
}

func (s *Service) importSelected(path string) (studio.Asset, error) {
	if !filepath.IsAbs(path) {
		return studio.Asset{}, errors.New("文件选择结果无效")
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return studio.Asset{}, errors.New("请选择普通媒体文件，不能选择目录或链接")
	}
	if before.Size() < 1 || before.Size() > maxAssetBytes {
		return studio.Asset{}, errors.New("素材为空或超过256MiB")
	}
	file, err := openSelected(path)
	if err != nil {
		return studio.Asset{}, errors.New("无法读取所选文件")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return studio.Asset{}, errors.New("所选文件已变化，请重新选择")
	}
	// Core and its media adapter remain authoritative for size/MIME and persistence.
	asset, err := s.library.Import(s.ctx, safeName(filepath.Base(path)), file)
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return studio.Asset{}, errors.New("素材文件读写失败")
	}
	return asset, err
}

// SaveAsset resolves only a verified library ID and opens the system save
// dialogue. The renderer can neither pick a filesystem destination nor open
// another file. Cancellation is deliberately not a successful download.
func (s *Service) SaveAsset(id string) error {
	if !s.busy.TryLock() {
		return errors.New("请先完成当前文件操作")
	}
	defer s.busy.Unlock()
	if _, err := uuid.Parse(id); err != nil {
		return errors.New("素材编号无效")
	}
	if err := s.ctx.Err(); err != nil {
		return err
	}
	asset, reader, err := s.library.OpenAsset(s.ctx, id)
	if err != nil {
		if errors.Is(err, studio.ErrNotFound) {
			return err
		}
		return errors.New("无法打开素材文件")
	}
	defer reader.Close()
	if asset.ID != id {
		return errors.New("素材编号与文件不一致")
	}
	ext, ok := extension(asset.MIME)
	if !ok || asset.Bytes < 1 || asset.Bytes > maxAssetBytes {
		return errors.New("素材类型或大小不支持导出")
	}
	destination, err := s.picker.ChooseSave(exportName(asset.Name, ext), ext)
	if err != nil {
		return errors.New("无法打开系统保存对话框")
	}
	if destination == "" {
		return ErrCancelled
	}
	return exportAsset(s.ctx, s.dataDir, destination, asset, reader)
}

// Wails' lifecycle hook is excluded from the renderer binding table.
func (s *Service) ServiceShutdown() error {
	s.cancel()
	return nil
}

func safeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"/\\|?*`, r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.Trim(name, ". "))
	if name == "" || len(name) > 200 {
		return "素材"
	}
	return name
}
func extension(mime string) (string, bool) {
	ext, ok := map[string]string{
		"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif",
		"video/mp4": ".mp4", "video/quicktime": ".mov", "video/webm": ".webm",
		"audio/mpeg": ".mp3", "audio/wav": ".wav",
	}[mime]
	return ext, ok
}
func exportName(name, ext string) string {
	name = safeName(name)
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if base == "" {
		base = "素材"
	}
	upper := strings.ToUpper(base)
	if upper == "CON" || upper == "PRN" || upper == "AUX" || upper == "NUL" || (len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) && upper[3] >= '1' && upper[3] <= '9') {
		base = "素材-" + base
	}
	return base + ext
}
