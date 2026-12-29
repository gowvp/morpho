package provider

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/ixugo/aigc-studio/internal/core/studio"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Public-only transport pins DNS resolution to the addresses actually dialled.
// Explicit HTTPS hosts are not allowed to resolve to local/cloud metadata.
func NewHTTP() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, e := net.SplitHostPort(addr)
		if e != nil {
			return nil, e
		}
		ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if e != nil {
			return nil, errors.New("供应商地址解析失败")
		}
		for _, ip := range ips {
			if !publicIP(ip) {
				return nil, errors.New("禁止访问本地或私有网络地址")
			}
		}
		d := net.Dialer{Timeout: 15 * time.Second}
		for _, ip := range ips {
			conn, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return conn, nil
			}
		}
		return nil, errors.New("供应商连接失败")
	}
	return &http.Client{Transport: t, Timeout: 180 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96"} {
		if netip.MustParsePrefix(p).Contains(ip) {
			return false
		}
	}
	return true
}
func noRedirect(c *http.Client) *http.Client {
	if c == nil {
		return NewHTTP()
	}
	copy := *c
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if copy.Timeout == 0 {
		copy.Timeout = 180 * time.Second
	}
	return &copy
}
func endpoint(base, path string) string { return strings.TrimRight(base, "/") + path }
func submitErr(status int) error {
	definite := status >= 400 && status < 500 && status != 408 && status != 409
	return &studio.SubmitError{Message: fmt.Sprintf("供应商请求失败（HTTP %d）", status), Definite: definite}
}
func send(ctx context.Context, cl *http.Client, method, addr, key, contentType string, body io.Reader, out any) error {
	req, e := http.NewRequestWithContext(ctx, method, addr, body)
	if e != nil {
		return errors.New("供应商地址无效")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, e := noRedirect(cl).Do(req)
	if e != nil {
		return errors.New("供应商请求未确认")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return submitErr(res.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, (8<<20)+1))
	if e != nil || len(b) > 8<<20 {
		return errors.New("供应商响应无效")
	}
	if e = json.Unmarshal(b, out); e != nil {
		return errors.New("供应商响应格式无效")
	}
	return nil
}
func sendJSON(ctx context.Context, cl *http.Client, method, addr, key string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil || len(b) > 64<<20 {
			return &studio.SubmitError{Message: "上传内容过大或无法编码", Definite: true}
		}
		r = bytes.NewReader(b)
	}
	return send(ctx, cl, method, addr, key, "application/json", r, out)
}
func download(ctx context.Context, cl *http.Client, raw, key string) (io.ReadCloser, error) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("媒体下载地址无效")
	}
	req, e := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if e != nil {
		return nil, errors.New("媒体下载地址无效")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, e := noRedirect(cl).Do(req)
	if e != nil {
		return nil, errors.New("媒体下载连接失败")
	}
	if res.StatusCode != 200 || res.ContentLength > 256<<20 {
		res.Body.Close()
		return nil, errors.New("媒体下载失败或文件过大")
	}
	return res.Body, nil
}

type boundedTransport struct{ base http.RoundTripper }
type limitedBody struct {
	io.Reader
	io.Closer
}

func (t boundedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	r, e := base.RoundTrip(req)
	if e != nil {
		return nil, e
	}
	if r.ContentLength > 64<<20 {
		r.Body.Close()
		return nil, errors.New("响应过大")
	}
	r.Body = limitedBody{io.LimitReader(r.Body, 64<<20), r.Body}
	return r, nil
}
