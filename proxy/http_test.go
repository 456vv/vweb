package proxy

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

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

		if err := WriteResponse(rec, resp); err != nil {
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
		if err := WriteResponse(rec, resp); err != nil {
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
		if err := WriteResponse(rec, resp); err != nil {
			t.Fatalf("WriteProxyResponse: %v", err)
		}
		if rec.Code != 204 || rec.Body.Len() != 0 {
			t.Errorf("204 处理异常: code=%d body=%q", rec.Code, rec.Body.String())
		}
	})

	t.Run("101 必须走升级通道", func(t *testing.T) {
		rec := httptest.NewRecorder()
		resp := newResp(101, strings.NewReader("x"), nil)
		if err := WriteResponse(rec, resp); err == nil {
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

// closeIdle 回收代理的空闲连接；实现不支持时静默跳过。
func closeIdle(rt http.RoundTripper) {
	if rt == nil {
		return
	}
	if c, ok := rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func TestCloseProxyIdle(t *testing.T) {
	c := &countingTransport{}
	closeIdle(c)
	closeIdle(c)
	if got := c.closes.Load(); got != 2 {
		t.Errorf("CloseIdleConnections 调用次数 = %d, 期望 2", got)
	}

	// 不支持回收的实现不应 panic
	closeIdle(&plainTransport{})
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
