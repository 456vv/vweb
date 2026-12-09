package vweb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func mustTarget(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := ProxyParseTarget(raw, "")
	if err != nil {
		t.Fatalf("ParseProxyTarget(%q) 失败: %v", raw, err)
	}
	return u
}

func TestIsProxyTarget(t *testing.T) {
	ok := []string{
		"http://api.internal/v1",
		"HTTP://api.internal/v1",
		"https://api.internal/v1",
		"https://api.internal",
		" http://api.internal/v1 ",
	}
	for _, s := range ok {
		if !ProxyIsTarget(s) {
			t.Errorf("IsProxyTarget(%q) = false, 期望 true", s)
		}
	}

	bad := []string{
		"",
		"/api/v1",
		"//api.internal/v1",
		"httpx://api.internal/v1",
		"ftp://api.internal/v1",
		"http://",
		"http:/api.internal",
	}
	for _, s := range bad {
		if ProxyIsTarget(s) {
			t.Errorf("IsProxyTarget(%q) = true, 期望 false", s)
		}
	}
}

func TestParseProxyTarget(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		query   string
		wantErr bool
		check   func(t *testing.T, u *url.URL)
	}{
		{
			name:  "带查询串",
			raw:   "http://api.internal/v1",
			query: "a=1&b=2",
			check: func(t *testing.T, u *url.URL) {
				if u.Scheme != "http" || u.Host != "api.internal" || u.Path != "/v1" {
					t.Errorf("unexpected %+v", u)
				}
				if u.RawQuery != "a=1&b=2" {
					t.Errorf("RawQuery = %q, 期望 %q", u.RawQuery, "a=1&b=2")
				}
			},
		},
		{
			name: "大写协议与端口",
			raw:  "HTTP://API.INTERNAL:8443/x",
			check: func(t *testing.T, u *url.URL) {
				if u.Scheme != "http" {
					t.Errorf("Scheme = %q, 期望小写 http", u.Scheme)
				}
				if u.Host != "API.INTERNAL:8443" {
					t.Errorf("Host = %q", u.Host)
				}
			},
		},
		{
			name:  "两侧空白被裁剪",
			raw:   " https://api.internal/x ",
			query: "k=v",
			check: func(t *testing.T, u *url.URL) {
				if u.Path != "/x" || u.RawQuery != "k=v" {
					t.Errorf("unexpected %+v", u)
				}
			},
		},
		{
			name:  "重写自带查询优先",
			raw:   "https://api.internal/x?k=v",
			query: "a=1",
			check: func(t *testing.T, u *url.URL) {
				if u.RawQuery != "k=v" {
					t.Errorf("RawQuery = %q, 期望 k=v", u.RawQuery)
				}
			},
		},
		{
			name: "解码后的空格路径会重新编码",
			raw:  "https://api.internal/a b",
			check: func(t *testing.T, u *url.URL) {
				if u.Path != "/a b" {
					t.Errorf("Path = %q", u.Path)
				}
				if u.EscapedPath() != "/a%20b" {
					t.Errorf("EscapedPath = %q, 期望 /a%%20b", u.EscapedPath())
				}
			},
		},
		{
			name: "保留原始转义 %2F",
			raw:  "https://api.internal/a%2Fb",
			check: func(t *testing.T, u *url.URL) {
				if u.Path != "/a/b" {
					t.Errorf("Path = %q", u.Path)
				}
				if u.RawPath != "/a%2Fb" {
					t.Errorf("RawPath = %q, 期望 /a%%2Fb", u.RawPath)
				}
			},
		},
		{
			name: "无路径补根",
			raw:  "https://api.internal",
			check: func(t *testing.T, u *url.URL) {
				if u.Path != "/" {
					t.Errorf("Path = %q, 期望 /", u.Path)
				}
			},
		},
		{
			name: "丢弃 fragment",
			raw:  "https://api.internal/x#frag",
			check: func(t *testing.T, u *url.URL) {
				if u.Path != "/x" || u.Fragment != "" || u.RawFragment != "" {
					t.Errorf("unexpected %+v", u)
				}
			},
		},
		{name: "协议相对 URL 非法", raw: "//api.internal/x", wantErr: true},
		{name: "非 http(s) 协议", raw: "ftp://api.internal/x", wantErr: true},
		{name: "缺少主机", raw: "http://", wantErr: true},
		{name: "相对路径", raw: "/api/x", wantErr: true},
		{name: "空串", raw: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := ProxyParseTarget(tt.raw, tt.query)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("期望报错，得到 %+v", u)
				}
				return
			}
			if err != nil {
				t.Fatalf("意外错误: %v", err)
			}
			tt.check(t, u)
		})
	}
}

func TestNewProxyRequest(t *testing.T) {
	r := httptest.NewRequest("POST", "http://site.example/api/x?a=1", strings.NewReader("payload"))
	r.RemoteAddr = "10.1.2.3:4321"
	r.Header.Set("Connection", "X-Drop, close")
	r.Header.Set("X-Drop", "keep")
	r.Header.Set("Keep-Alive", "timeout=5")
	r.Header.Set("TE", "trailers")
	r.Header.Set("Proxy-Connection", "keep-alive")
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Trailer", "X-T")
	r.Header.Set("Transfer-Encoding", "chunked")
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	r.Header.Set("Accept", "*/*")

	target := mustTarget(t, "https://api.internal:8443/v1/x")

	// target 模式：Host 用上游
	out, err := NewProxyRequest(r, target, ProxyOptions{HostMode: HostModeTarget, Forwarded: true, Proto: "https"})
	if err != nil {
		t.Fatalf("NewProxyRequest: %v", err)
	}
	if out.RequestURI != "" {
		t.Errorf("RequestURI 应清空，得到 %q", out.RequestURI)
	}
	if out.Host != "api.internal:8443" {
		t.Errorf("Host = %q, 期望 api.internal:8443", out.Host)
	}
	if out.URL.String() != target.String() {
		t.Errorf("URL = %q", out.URL.String())
	}
	if got := out.Header.Get("X-Forwarded-For"); got != "203.0.113.9, 10.1.2.3" {
		t.Errorf("X-Forwarded-For = %q", got)
	}
	if got := out.Header.Get("X-Forwarded-Proto"); got != "https" {
		t.Errorf("X-Forwarded-Proto = %q", got)
	}
	if got := out.Header.Get("X-Forwarded-Host"); got != "site.example" {
		t.Errorf("X-Forwarded-Host = %q", got)
	}
	if out.Header.Get("Accept") != "*/*" {
		t.Errorf("业务标头丢失: %+v", out.Header)
	}

	// preserve 模式：Host 透传原站点
	outPres, err := NewProxyRequest(r, target, ProxyOptions{HostMode: HostModePreserve, Forwarded: true, Proto: "http"})
	if err != nil {
		t.Fatalf("NewProxyRequest: %v", err)
	}
	if outPres.Host != "site.example" {
		t.Errorf("Host = %q, 期望透传 site.example", outPres.Host)
	}

	// 关闭 Forwarded 时不补头
	outNoFw, err := NewProxyRequest(r, target, ProxyOptions{HostMode: HostModeTarget, Forwarded: false})
	if err != nil {
		t.Fatalf("NewProxyRequest: %v", err)
	}
	// 关闭 Forwarded 后不再追加，但不删除调用方已有的头。
	if got := outNoFw.Header.Get("X-Forwarded-For"); got != "203.0.113.9" {
		t.Errorf("Forwarded 关闭后 X-Forwarded-For = %q, 期望保留原值", got)
	}
	if outNoFw.Header.Get("X-Forwarded-Proto") != "" || outNoFw.Header.Get("X-Forwarded-Host") != "" {
		t.Error("Forwarded 关闭后不应新增 X-Forwarded-Proto/Host")
	}

	// 逐跳标头必须剥离（含 Connection 头列举的自定义头）
	for _, h := range []string{"Connection", "X-Drop", "Keep-Alive", "TE", "Proxy-Connection", "Upgrade", "Trailer", "Transfer-Encoding"} {
		if v := out.Header.Get(h); v != "" {
			t.Errorf("逐跳标头 %q 未被剥离，得到 %q", h, v)
		}
	}

	// 原请求不能被修改
	if r.Header.Get("X-Drop") != "keep" || r.RequestURI == "" || r.Host != "site.example" {
		t.Errorf("原请求被修改: %+v", r)
	}
	body, err := io.ReadAll(out.Body)
	if err != nil || string(body) != "payload" {
		t.Errorf("body 未透传: %q %v", body, err)
	}
	if out.Context() != r.Context() {
		t.Error("上下文未继承，客户端断开不会取消上游请求")
	}
}

func TestWriteProxyResponse(t *testing.T) {
	newResp := func(status int, body io.Reader, trailer http.Header) *http.Response {
		return &http.Response{
			StatusCode: status,
			Status:     http.StatusText(status),
			Header: http.Header{
				"Content-Type": {"text/plain; charset=utf-8"},
				"X-Upstream":   {"1"},
				"Connection":   {"close"},
				"Keep-Alive":   {"timeout=5"},
				"Server":       {"upstream-server"},
			},
			Body:       io.NopCloser(body),
			Trailer:    trailer,
			Proto:      "HTTP/1.1",
			ProtoMajor: 1,
			ProtoMinor: 1,
		}
	}

	t.Run("基本响应", func(t *testing.T) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Server", "vweb")
		rec.Header().Set("Content-Type", "text/html")

		resp := newResp(201, strings.NewReader("hello world"), nil)
		resp.Header.Set("Content-Length", "11")
		resp.ContentLength = 11

		if err := ProxyWriteResponse(rec, resp); err != nil {
			t.Fatalf("WriteProxyResponse: %v", err)
		}
		if rec.Code != 201 {
			t.Errorf("Code = %d, 期望 201", rec.Code)
		}
		if rec.Body.String() != "hello world" {
			t.Errorf("body = %q", rec.Body.String())
		}
		if rec.Header().Get("X-Upstream") != "1" {
			t.Errorf("业务标头未拷贝: %+v", rec.Header())
		}
		if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Errorf("Content-Type = %q", rec.Header().Get("Content-Type"))
		}
		// 服务端默认的 Server 头不应泄露，上游的应该被拷贝
		if rec.Header().Get("Server") != "upstream-server" {
			t.Errorf("Server = %q", rec.Header().Get("Server"))
		}
		for _, h := range []string{"Connection", "Keep-Alive"} {
			if rec.Header().Get(h) != "" {
				t.Errorf("逐跳标头 %q 不应下发", h)
			}
		}
	})

	t.Run("Trailer 声明并回填", func(t *testing.T) {
		rec := httptest.NewRecorder()
		resp := newResp(200, strings.NewReader("body"), http.Header{"X-End": {"done"}})
		if err := ProxyWriteResponse(rec, resp); err != nil {
			t.Fatalf("WriteProxyResponse: %v", err)
		}
		if got := rec.Header().Get(http.TrailerPrefix + "X-End"); got != "done" {
			t.Errorf("TrailerPrefix 回填 = %q, 期望 done", got)
		}
		if got := rec.Result().Trailer.Get("X-End"); got != "done" {
			t.Errorf("Result().Trailer = %+v", rec.Result().Trailer)
		}
	})

	t.Run("空 body 与无 body", func(t *testing.T) {
		rec := httptest.NewRecorder()
		resp := newResp(204, nil, nil)
		if err := ProxyWriteResponse(rec, resp); err != nil {
			t.Fatalf("WriteProxyResponse: %v", err)
		}
		if rec.Code != 204 || rec.Body.Len() != 0 {
			t.Errorf("204 处理异常: code=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("101 必须走升级通道", func(t *testing.T) {
		rec := httptest.NewRecorder()
		resp := newResp(101, strings.NewReader("x"), nil)
		if err := ProxyWriteResponse(rec, resp); err == nil {
			t.Error("101 响应应报错，避免被当成普通响应写出")
		}
	})
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestProxyStatus(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if got := ProxyStatus(errors.New("refused"), ctx); got != 499 {
		t.Errorf("客户端已断开应返回 499，得到 %d", got)
	}
	if got := ProxyStatus(context.DeadlineExceeded, context.Background()); got != http.StatusGatewayTimeout {
		t.Errorf("DeadlineExceeded 应返回 504，得到 %d", got)
	}
	if got := ProxyStatus(timeoutErr{}, context.Background()); got != http.StatusGatewayTimeout {
		t.Errorf("net 超时应返回 504，得到 %d", got)
	}
	if got := ProxyStatus(errors.New("connection refused"), context.Background()); got != http.StatusBadGateway {
		t.Errorf("普通错误应返回 502，得到 %d", got)
	}
}

type countingTransport struct {
	closes atomic.Int32
}

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no")
}

func (c *countingTransport) CloseIdleConnections() { c.closes.Add(1) }

func TestCloseProxyIdle(t *testing.T) {
	c := &countingTransport{}
	ProxyCloseIdle(c)
	ProxyCloseIdle(c)
	if got := c.closes.Load(); got != 2 {
		t.Errorf("CloseIdleConnections 调用次数 = %d, 期望 2", got)
	}

	// 不支持回收的实现不应 panic
	ProxyCloseIdle(&plainTransport{})
}

type plainTransport struct{}

func (plainTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no")
}

func TestRemoveHopHeaders(t *testing.T) {
	h := http.Header{
		"Connection":          {"X-Custom, keep-alive"},
		"X-Custom":            {"should-be-removed"},
		"Keep-Alive":          {"timeout=5"},
		"Proxy-Authorization": {"Basic xx"},
		"Transfer-Encoding":   {"chunked"},
		"X-Business":          {"kept"},
	}
	RemoveHopHeaders(h)

	if h.Get("Connection") != "" || h.Get("X-Custom") != "" || h.Get("Keep-Alive") != "" ||
		h.Get("Proxy-Authorization") != "" || h.Get("Transfer-Encoding") != "" {
		t.Errorf("逐跳标头未剥离: %+v", h)
	}
	if h.Get("X-Business") != "kept" {
		t.Errorf("业务标头被误删: %+v", h)
	}
}

func TestProxyStatusMaxBytes(t *testing.T) {
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "http://site.example/x", strings.NewReader("0123456789"))
	body := http.MaxBytesReader(rec, r.Body, 1)
	if _, err := io.ReadAll(body); err == nil {
		t.Fatal("期望读取超限报错")
	} else if got := ProxyStatus(err, context.Background()); got != http.StatusRequestEntityTooLarge {
		t.Errorf("请求体超限应返回 413，得到 %d", got)
	}
}
