package bootstrap

import (
	"context"
	"errors"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"github.com/ixugo/aigc-studio/internal/core/studio/stores/studiodb"
	"github.com/ixugo/aigc-studio/internal/credential"
	"github.com/ixugo/aigc-studio/internal/media"
	"github.com/ixugo/aigc-studio/internal/provider"
	"github.com/ixugo/aigc-studio/internal/provider/facefusion"
	"os"
	"path/filepath"
	"sync"
	"time"
)

func DefaultDataDir() (string, error) {
	d, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(d, "AIGC Studio"), nil
}
func Open(dataDir string) (*studio.Core, func(), error) {
	if e := os.MkdirAll(dataDir, 0700); e != nil {
		return nil, nil, errors.New("无法创建数据目录")
	}
	st, e := os.Lstat(dataDir)
	if e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errors.New("数据目录无效")
	}
	unlock, e := lockDataDir(dataDir)
	if e != nil {
		return nil, nil, e
	}
	db, dbClose, e := studiodb.Open(dataDir)
	if e != nil {
		unlock()
		return nil, nil, errors.New("打开本地数据库失败")
	}
	blobs, blobsClose, e := media.Open(dataDir)
	if e != nil {
		dbClose()
		unlock()
		return nil, nil, errors.New("打开素材库失败")
	}
	http := provider.NewHTTP()
	adapters := map[string]studio.Adapter{
		"mock":                    provider.Demo{},
		"openai_images":           provider.Images{HTTP: http},
		"openai_compatible_video": provider.CompatibleVideo{HTTP: http},
		"kling":                   provider.Kling{HTTP: http},
		"wan":                     provider.Wan{HTTP: http},
		"seedance":                provider.Seedance{HTTP: http},
	}
	if os.Getenv("AIGC_ENABLE_FACEFUSION") == "1" {
		probe, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		if a, e := facefusion.New(probe); e == nil {
			adapters["facefusion-local"] = a
		}
		cancel()
	}
	core := studio.New(db, blobs, credential.New(credential.System()), adapters)
	ctx, cancel := context.WithCancel(context.Background())
	if e = core.SeedProviders(ctx); e != nil {
		cancel()
		blobsClose()
		dbClose()
		unlock()
		return nil, nil, errors.New("初始化演示供应商失败")
	}
	done := make(chan struct{})
	go func() { defer close(done); _ = core.Run(ctx) }()
	var once sync.Once
	cleanup := func() { once.Do(func() { cancel(); <-done; blobsClose(); dbClose(); unlock() }) }
	return core, cleanup, nil
}
