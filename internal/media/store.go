package media

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/ixugo/aigc-studio/internal/core/studio"
)

const MaxAssetBytes int64 = 256 << 20

type Store struct{ root *os.Root }

func Open(dataDir string) (*Store, func(), error) {
	path := filepath.Join(dataDir, "media")
	if e := os.MkdirAll(path, 0700); e != nil {
		return nil, nil, e
	}
	r, e := os.OpenRoot(path)
	if e != nil {
		return nil, nil, e
	}
	return &Store{root: r}, func() { _ = r.Close() }, nil
}
func format(head []byte) (mime, ext string, ok bool) {
	m := http.DetectContentType(head)
	switch m {
	case "image/png":
		return m, ".png", true
	case "image/jpeg":
		return m, ".jpg", true
	case "image/webp":
		return m, ".webp", true
	case "image/gif":
		return m, ".gif", true
	case "video/mp4":
		return m, ".mp4", true
	case "video/quicktime":
		return m, ".mov", true
	case "video/webm":
		return m, ".webm", true
	case "audio/mpeg":
		return m, ".mp3", true
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio/wav", ".wav", true
	}
	// MOV/MP4 ftyp boxes may be classified octet-stream by DetectContentType.
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		if string(head[8:12]) == "qt  " {
			return "video/quicktime", ".mov", true
		}
		switch string(head[8:12]) {
		case "isom", "iso2", "mp41", "mp42", "avc1", "M4V ", "dash", "mmp4":
			return "video/mp4", ".mp4", true
		}
	}
	return "", "", false
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(p)
}
func (s *Store) Save(ctx context.Context, id, name string, r io.Reader, generated, mock bool, jobID string) (studio.Asset, error) {
	if _, e := uuid.Parse(id); e != nil {
		return studio.Asset{}, errors.New("非法素材编号")
	}
	// The user-supplied filename is display-only and cannot influence a path.
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(c rune) rune {
		if c < 32 || c == 127 {
			return -1
		}
		return c
	}, name)
	if name == "" || name == "." || len(name) > 255 {
		name = "素材"
	}
	buf := bufio.NewReader(contextReader{ctx: ctx, r: r})
	head, e := buf.Peek(512)
	if e != nil && e != io.EOF && e != bufio.ErrBufferFull {
		return studio.Asset{}, errors.New("读取素材失败")
	}
	mime, ext, ok := format(head)
	if !ok {
		return studio.Asset{}, errors.New("不支持的素材格式")
	}
	// Stable path for generated assets allows recovery without duplicating output.
	dir := "library"
	if generated {
		dir = "outputs"
	}
	if e := s.root.MkdirAll(dir, 0700); e != nil {
		return studio.Asset{}, e
	}
	target := filepath.Join(dir, id+ext)
	temp := filepath.Join(dir, id+"-"+uuid.New().String()+".tmp")
	f, e := s.root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return studio.Asset{}, e
	}
	defer s.root.Remove(temp)
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(buf, MaxAssetBytes+1))
	if e == nil && n > 0 && n <= MaxAssetBytes {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil || n <= 0 || n > MaxAssetBytes {
		return studio.Asset{}, errors.New("素材写入失败或超过256MiB")
	}
	if err := s.validate(temp, mime, n); err != nil {
		return studio.Asset{}, err
	}
	hash := hex.EncodeToString(h.Sum(nil))
	if old, e := s.root.Open(target); e == nil {
		check := sha256.New()
		sz, ce := io.Copy(check, old)
		old.Close()
		if ce != nil || sz != n || hex.EncodeToString(check.Sum(nil)) != hash {
			return studio.Asset{}, errors.New("同一任务结果内容已变化，拒绝覆盖")
		}
	} else if errors.Is(e, os.ErrNotExist) {
		if e = s.root.Rename(temp, target); e != nil {
			return studio.Asset{}, e
		}
	} else {
		return studio.Asset{}, e
	}
	if generated {
		name = name + ext
	}
	return studio.Asset{ID: id, Name: name, MIME: mime, Bytes: n, SHA256: hash, StorageKey: target, Generated: generated, Mock: mock, JobID: jobID, CreatedAt: time.Now()}, nil
}
func (s *Store) Open(ctx context.Context, a studio.Asset) (io.ReadSeekCloser, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if a.StorageKey == "" || filepath.IsAbs(a.StorageKey) || !filepath.IsLocal(a.StorageKey) {
		return nil, fmt.Errorf("非法存储路径")
	}
	f, e := s.root.Open(a.StorageKey)
	if e != nil {
		return nil, e
	}
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() != a.Bytes {
		f.Close()
		return nil, errors.New("素材文件已变化")
	}
	return f, nil
}
func (s *Store) Remove(ctx context.Context, a studio.Asset) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	if !filepath.IsLocal(a.StorageKey) {
		return errors.New("非法存储路径")
	}
	return s.root.Remove(a.StorageKey)
}

var _ studio.BlobStore = (*Store)(nil)

func (s *Store) validate(path, mime string, n int64) error {
	f, e := s.root.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	invalid := errors.New("素材内容不完整或格式无效")
	switch mime {
	case "image/png", "image/jpeg", "image/gif":
		cfg, _, e := image.DecodeConfig(f)
		if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 16384 || cfg.Height > 16384 {
			return invalid
		}
	case "image/webp":
		var b [12]byte
		if _, e = io.ReadFull(f, b[:]); e != nil || string(b[:4]) != "RIFF" || string(b[8:]) != "WEBP" || int64(binary.LittleEndian.Uint32(b[4:8]))+8 != n {
			return invalid
		}
	case "video/mp4", "video/quicktime":
		var head [16]byte
		var moov, mdat bool
		for pos := int64(0); pos < n; {
			if n-pos < 8 {
				return invalid
			}
			if _, e = f.ReadAt(head[:8], pos); e != nil {
				return invalid
			}
			size := int64(binary.BigEndian.Uint32(head[:4]))
			typ := string(head[4:8])
			minSize := int64(8)
			switch size {
			case 0:
				size = n - pos
			case 1:
				if _, e = f.ReadAt(head[8:], pos+8); e != nil {
					return invalid
				}
				u := binary.BigEndian.Uint64(head[8:])
				if u > uint64(n-pos) {
					return invalid
				}
				size = int64(u)
				minSize = 16
			}
			if size < minSize || size > n-pos {
				return invalid
			}
			if typ == "moov" {
				moov = true
			}
			if typ == "mdat" {
				mdat = true
			}
			pos += size
		}
		if !moov || !mdat {
			return invalid
		}
	}
	return nil
}
