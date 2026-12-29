package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/ixugo/aigc-studio/internal/core/studio"
)

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func inManagedDataDir(dataDir, dir string) bool {
	if dataDir == "" {
		return false
	}
	managed, err := os.Stat(dataDir)
	if err != nil {
		return false
	}
	for {
		if info, err := os.Stat(dir); err == nil && os.SameFile(managed, info) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func exportAsset(ctx context.Context, dataDir, destination string, asset studio.Asset, source io.Reader) error {
	if !filepath.IsAbs(destination) || asset.Bytes < 1 || asset.Bytes > maxAssetBytes {
		return errors.New("保存目标或素材大小无效")
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil || inManagedDataDir(dataDir, dir) {
		return errors.New("请选择应用数据目录之外的有效保存位置")
	}
	name := filepath.Base(destination)
	if name == "." || name == ".." || !filepath.IsLocal(name) {
		return errors.New("保存文件名无效")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return errors.New("无法打开保存目录")
	}
	defer root.Close()
	before, err := root.Lstat(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法检查保存目标")
	}
	if before != nil && !before.Mode().IsRegular() {
		return errors.New("不能覆盖目录、设备或符号链接")
	}
	temp := ".aigc-export-" + uuid.New().String() + ".tmp"
	out, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("无法新建导出文件")
	}
	defer root.Remove(temp)
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(out, hash), io.LimitReader(contextReader{ctx, source}, asset.Bytes+1))
	if copyErr == nil && n == asset.Bytes {
		copyErr = out.Sync()
	}
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil || n != asset.Bytes {
		return errors.New("保存失败：素材长度不一致或写入失败")
	}
	if asset.SHA256 == "" || !strings.EqualFold(asset.SHA256, hex.EncodeToString(hash.Sum(nil))) {
		return errors.New("保存失败：素材内容校验不一致")
	}
	if err = ctx.Err(); err != nil {
		return err
	}

	if before == nil {
		// Link installs the fully verified file without overwriting a name
		// introduced by another process after the save dialogue.
		if err = root.Link(temp, name); err == nil {
			return nil
		}
		if errors.Is(err, os.ErrExist) {
			return errors.New("保存目标已出现，请重新选择")
		}
		// Removable drives and some network file systems do not support
		// links. Create exclusively, never fall back to truncating.
		return copyNewExport(ctx, root, temp, name, asset.Bytes)
	}

	// The system save dialogue confirms existing filenames. Check that the
	// same regular file is still present before replacing it atomically.
	current, err := root.Lstat(name)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) {
		return errors.New("保存目标已变化，请重新选择")
	}
	if err = root.Rename(temp, name); err != nil {
		return errors.New("无法替换保存文件")
	}
	return nil
}

func copyNewExport(ctx context.Context, root *os.Root, temp, name string, size int64) error {
	reader, err := root.Open(temp)
	if err != nil {
		return errors.New("无法读取已校验的导出文件")
	}
	defer reader.Close()
	target, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("无法创建保存目标，可能已存在")
	}
	identity, _ := target.Stat()
	n, copyErr := io.Copy(target, contextReader{ctx, reader})
	if copyErr == nil && n == size {
		copyErr = target.Sync()
	}
	closeErr := target.Close()
	if copyErr != nil || closeErr != nil || n != size {
		// Only remove the partial output we created ourselves.
		if current, err := root.Lstat(name); err == nil && identity != nil && os.SameFile(identity, current) {
			_ = root.Remove(name)
		}
		return errors.New("保存失败，未完成的输出已清理")
	}
	return nil
}
