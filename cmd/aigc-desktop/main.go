//go:build !server

package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/gin-gonic/gin"
	"github.com/ixugo/aigc-studio/internal/bootstrap"
	"github.com/ixugo/aigc-studio/internal/desktop"
	"github.com/ixugo/aigc-studio/internal/web/studioapi"
	webassets "github.com/ixugo/aigc-studio/web"
	godddweb "github.com/ixugo/goddd/pkg/web"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed assets/icon.png
var icon []byte

func run(dataDir string) error {
	if _, err := fs.Stat(webassets.FS, "index.html"); err != nil {
		return errors.New("桌面资源尚未构建，请先在 web 执行 yarn build")
	}
	var err error
	if dataDir == "" {
		dataDir, err = bootstrap.DefaultDataDir()
		if err != nil {
			return err
		}
	}
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dataDir, 0700); err != nil {
		return errors.New("无法创建应用数据目录")
	}
	info, err := os.Lstat(dataDir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("应用数据目录不安全")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return errors.New("应用数据目录须仅允许当前用户访问")
	}
	core, cleanup, err := bootstrap.Open(dataDir)
	if err != nil {
		return err
	}
	defer cleanup()
	picker := &desktop.NativePicker{}
	service := desktop.NewService(core, picker, dataDir)
	defer service.ServiceShutdown()
	gin.SetMode(gin.ReleaseMode)
	godddweb.SetRelease()
	api := studioapi.New(core)
	app := application.New(application.Options{
		Name:        "AIGC Studio",
		Icon:        icon,
		Description: "AIGC Studio",
		Services:    []application.Service{application.NewService(service)},
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(webassets.FS), Middleware: desktop.AssetMiddleware(api), DisableLogging: true},
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	picker.App = app
	picker.Window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "AIGC Studio", URL: "/", Width: 1320, Height: 880, MinWidth: 880, MinHeight: 640,
		InitialPosition:  application.WindowCentered,
		BackgroundColour: application.NewRGB(248, 249, 249),
		// Deliberately use native chooser or browser File objects, not
		// renderer-supplied native path drag/drop events.
		EnableFileDrop: false,
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionMicrophone:    application.PermissionDeny,
			application.PermissionCamera:        application.PermissionDeny,
			application.PermissionGeolocation:   application.PermissionDeny,
			application.PermissionNotifications: application.PermissionDeny,
		},
	})
	return app.Run()
}
func main() {
	dataDir := flag.String("data-dir", "", "应用数据目录；默认系统用户目录")
	flag.Parse()
	if err := run(*dataDir); err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		// Startup errors must not dump provider arguments or credential data.
		log.Print(fmt.Sprintf("AIGC Studio 启动失败：%v", err))
		os.Exit(1)
	}
}
