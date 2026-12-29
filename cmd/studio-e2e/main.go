//go:build e2e

// A local-only test server for the exact production API and built UI.
//
package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/ixugo/aigc-studio/internal/bootstrap"
	"github.com/ixugo/aigc-studio/internal/web/studioapi"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

func main() {
	data := flag.String("data-dir", "", "explicit isolated data directory")
	web := flag.String("web", "web/dist", "built assets")
	addr := flag.String("addr", "127.0.0.1:0", "loopback test address")
	flag.Parse()
	if *data == "" || !strings.HasPrefix(*addr, "127.0.0.1:") {
		log.Fatal("test requires explicit isolated local bind and data directory")
	}
	c, close, e := bootstrap.Open(*data)
	if e != nil {
		log.Fatal(e)
	}
	defer close()
	api := studioapi.New(c)
	files := http.FileServer(http.Dir(*web))
	ln, e := net.Listen("tcp", *addr)
	if e != nil {
		log.Fatal(e)
	}
	fmt.Println("LISTEN=" + ln.Addr().String())
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/") {
			api.ServeHTTP(w, r)
		} else {
			files.ServeHTTP(w, r)
		}
	}), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() { <-ctx.Done(); _ = server.Shutdown(context.Background()) }()
	if e = server.Serve(ln); e != nil && e != http.ErrServerClosed {
		log.Fatal(e)
	}
}
