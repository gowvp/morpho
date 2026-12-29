//go:build server

// This is a loopback-only Wails IPC integration fixture, not the desktop app.
// It uses synthetic files and a fixed picker, never actual user's data.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/ixugo/aigc-studio/internal/bootstrap"
	"github.com/ixugo/aigc-studio/internal/desktop"
	"github.com/ixugo/aigc-studio/internal/web/studioapi"
	webassets "github.com/ixugo/aigc-studio/web"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type fixturePicker struct{ source, destination string }

func (p fixturePicker) ChooseFiles() ([]string, error)         { return []string{p.source}, nil }
func (p fixturePicker) ChooseSave(_, _ string) (string, error) { return p.destination, nil }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	ready := flag.String("ready", "", "private ready descriptor")
	flag.Parse()
	if *ready == "" {
		return fmt.Errorf("ready path required")
	}
	dir, err := os.MkdirTemp("", "aigc-wails-fixture-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	data := filepath.Join(dir, "data")
	source := filepath.Join(dir, "synthetic.png")
	destination := filepath.Join(dir, "download.png")
	minimal, err := os.ReadFile("internal/provider/fixtures/demo.png")
	if err != nil {
		return err
	}
	if err = os.WriteFile(source, minimal, 0600); err != nil {
		return err
	}
	core, closeCore, err := bootstrap.Open(data)
	if err != nil {
		return err
	}
	defer closeCore()
	service := desktop.NewService(core, fixturePicker{source: source, destination: destination}, data)
	defer service.ServiceShutdown()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	secretBytes := make([]byte, 24)
	if _, err = rand.Read(secretBytes); err != nil {
		return err
	}
	secret := base64.RawURLEncoding.EncodeToString(secretBytes)
	if err = os.Setenv("WAILS_SERVER_HOST", "127.0.0.1"); err != nil {
		return err
	}
	if err = os.Setenv("WAILS_SERVER_PORT", strconv.Itoa(port)); err != nil {
		return err
	}
	api := studioapi.New(core)
	middleware := func(next http.Handler) http.Handler {
		protected := desktop.AssetMiddleware(api)(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-AIGC-Fixture")), []byte(secret)) != 1 {
				http.Error(w, "fixture authentication required", http.StatusForbidden)
				return
			}
			protected.ServeHTTP(w, r)
		})
	}
	descriptor, _ := json.Marshal(map[string]any{"url": fmt.Sprintf("http://127.0.0.1:%d", port), "secret": secret, "destination": destination, "source": source})
	if err = os.WriteFile(*ready, descriptor, 0600); err != nil {
		return err
	}
	defer os.Remove(*ready)
	app := application.New(application.Options{
		Name:     "AIGC Wails IPC fixture",
		Server:   application.ServerOptions{Host: "127.0.0.1", Port: port},
		Services: []application.Service{application.NewService(service)},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(webassets.FS), Middleware: middleware, DisableLogging: true},
	})
	return app.Run()
}
