package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/456vv/vweb/v3/server/config"
)

// echoUpstream 回显上游看到的关键信息，便于断言转发语义。
func echoUpstream() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Upstream", "1")
		fmt.Fprintf(w, "proto=%s method=%s path=%s query=%s host=%s xff=%s xfp=%s xfh=%s body=%s",
			r.Proto, r.Method, r.URL.Path, r.URL.RawQuery, r.Host,
			r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Forwarded-Proto"),
			r.Header.Get("X-Forwarded-Host"), body)
	})
}

func newTestProxy(t *testing.T, conf config.SiteProxy) *proxyClient {
	t.Helper()
	c, err := newProxyClient("test", conf)
	if err != nil {
		t.Fatalf("newProxyClient: %v", err)
	}
	return c
}

func doForward(t *testing.T, c *proxyClient, target string, req *http.Request, site *config.Site) *httptest.ResponseRecorder {
	t.Helper()

	u, isRuote := proxyRouteTarget(target, req.URL.RawQuery)
	if !isRuote {
		t.Fatal("proxyRouteTarget 未正确解析路由目标")
	}

	rec := httptest.NewRecorder()
	if err := c.forward(rec, req, u, site); err != nil {
		t.Fatalf("forward 返回错误: %v", err)
	}
	return rec
}

func TestProxyClientForward_Basic(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{XForwardedEnable: true})
	rec := doForward(t, c, upstream.URL+"/api/v1", httptest.NewRequest("POST", "http://site.example/api/v1?a=1&b=2", strings.NewReader("payload")), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Code = %d, 期望 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"proto=HTTP/1.1",
		"method=POST",
		"path=/api/v1",
		"query=a=1&b=2",
		"host=" + strings.TrimPrefix(upstream.URL, "http://"), // HostMode 默认 target
		"xff=192.0.2.1",
		"xfp=http",
		"xfh=site.example",
		"body=payload",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("上游回显缺少 %q，实际: %s", want, body)
		}
	}
	if rec.Header().Get("X-Upstream") != "1" {
		t.Errorf("响应标头未从上游拷贝: %+v", rec.Header())
	}
	if rec.Header().Get("Connection") != "" {
		t.Error("响应不应携带 Connection 标头")
	}
}

func TestProxyClientForward_PreserveHost(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{HostMode: "preserve"})
	rec := doForward(t, c, upstream.URL+"/x", httptest.NewRequest("GET", "http://site.example/x", nil), nil)

	if got := rec.Body.String(); !strings.Contains(got, "host=site.example") {
		t.Errorf("preserve 模式应透传原 Host，实际: %s", got)
	}
}

func TestProxyClientForward_DisabledForwarded(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{XForwardedEnable: false})
	rec := doForward(t, c, upstream.URL+"/x", httptest.NewRequest("GET", "http://site.example/x", nil), nil)
	if strings.Contains(rec.Body.String(), "xff=192.0.2.1") {
		t.Error("Forwarded 关闭后不应写 X-Forwarded-For")
	}
}

func TestProxyClientForward_GatewayTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()

	c := newTestProxy(t, config.SiteProxy{ResponseHeaderTimeout: 30})
	rec := doForward(t, c, srv.URL+"/x", httptest.NewRequest("GET", "http://site.example/x", nil), nil)
	if rec.Code != http.StatusGatewayTimeout {
		t.Errorf("响应头超时应 504，得到 %d", rec.Code)
	}
}

func TestProxyClientForward_ClientDisconnectIsSilent(t *testing.T) {
	c := newTestProxy(t, config.SiteProxy{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("GET", "http://site.example/x", nil).WithContext(ctx)
	rec := doForward(t, c, "http://127.0.0.1:1/x", req, nil)
	if rec.Body.Len() != 0 {
		t.Errorf("客户端已断开时不应写响应体，得到 %q", rec.Body.String())
	}
	if rec.Code >= 400 {
		t.Errorf("客户端已断开时不应写错误状态，得到 %d", rec.Code)
	}
}

func TestProxyClientForward_ErrorPage(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "upstream.html"), []byte("upstream down"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := &config.Site{
		Directory: config.SiteDirectory{Root: root},
		ErrorPage: map[string]string{"502": "upstream.html"},
	}

	c := newTestProxy(t, config.SiteProxy{ErrorPageEnabled: true})
	rec := doForward(t, c, "http://127.0.0.1:1/x", httptest.NewRequest("GET", "http://site.example/x", nil), site)
	if rec.Code != http.StatusBadGateway || rec.Body.String() != "upstream down" {
		t.Errorf("未使用站点错误页: code=%d body=%q", rec.Code, rec.Body.String())
	}

	cOff := newTestProxy(t, config.SiteProxy{})
	rec = doForward(t, cOff, "http://127.0.0.1:1/x", httptest.NewRequest("GET", "http://site.example/x", nil), site)
	if rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "upstream down") {
		t.Errorf("DisableErrorPage 后不应使用错误页: code=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestProxyClientForward_HTTP2OverTLS(t *testing.T) {
	srv := httptest.NewUnstartedServer(echoUpstream())
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c := newTestProxy(t, config.SiteProxy{
		Protocols: []string{"http1", "http2"},
		TLS:       &config.SitePluginTLS{InsecureSkipVerify: true},
	})
	rec := doForward(t, c, srv.URL+"/x", httptest.NewRequest("GET", "https://site.example/x", nil), nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("Code = %d, 期望 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "proto=HTTP/2.0") {
		t.Errorf("未协商出 HTTP/2: %s", rec.Body.String())
	}
}

func TestProxyClientForward_H2C(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	protos := new(http.Protocols)
	protos.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: echoUpstream(), Protocols: protos}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	c := newTestProxy(t, config.SiteProxy{Protocols: []string{"h2c"}})
	rec := doForward(t, c, "http://"+ln.Addr().String()+"/x", httptest.NewRequest("GET", "http://site.example/x", nil), nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("Code = %d, 期望 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "proto=HTTP/2.0") {
		t.Errorf("未协商出 h2c: %s", rec.Body.String())
	}
}

func TestProxyClientForward_WebSocketUpgrade(t *testing.T) {
	uln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer uln.Close()
	go func() {
		for {
			conn, err := uln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				if _, err := br.ReadString('\n'); err != nil {
					return
				}
				for {
					line, err := br.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" || line == "\n" {
						break
					}
				}
				fmt.Fprint(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: echo\r\nConnection: Upgrade\r\n\r\n")
				io.Copy(c, c)
			}(conn)
		}
	}()

	target := "http://" + uln.Addr().String() + "/ws"
	c := newTestProxy(t, config.SiteProxy{})

	// 用真实服务器触发 Hijack，验证升级通道完整可用。
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, isRuote := proxyRouteTarget(target, r.URL.RawQuery)
		if !isRuote {
			t.Fatal("proxyRouteTarget 未正确解析路由目标")
		}

		if err := c.forward(w, r, u, nil); err != nil {
			t.Errorf("forward(upgrade): %v", err)
		}
	}))
	defer gateway.Close()
	conn, err := net.Dial("tcp", strings.TrimPrefix(gateway.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// 防止实现回归时测试无限等待。
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	req := "GET /ws HTTP/1.1\r\nHost: site.example\r\nUpgrade: echo\r\nConnection: Upgrade\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatalf("未读到 101 响应: %v", err)
	}
	if !strings.HasPrefix(statusLine, "HTTP/1.1 101") {
		t.Fatalf("响应不是 101: %q", statusLine)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("读取响应头失败: %v", err)
		}
		if line == "\r\n" || line == "\n" {
			break
		}
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(br, buf); err != nil {
		t.Fatalf("升级后读取失败: %v", err)
	}
	if string(buf) != "ping" {
		t.Errorf("升级后双向通道异常，读到 %q", buf)
	}
}

func TestProxyClientForward_UpgradeWithoutHijacker(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{})
	rec := httptest.NewRecorder() // 不实现 Hijacker
	req := httptest.NewRequest("GET", "http://site.example/ws", nil)
	req.Header.Set("Upgrade", "echo")
	req.Header.Set("Connection", "Upgrade")

	u, isRuote := proxyRouteTarget(upstream.URL+"/ws", req.URL.RawQuery)
	if !isRuote {
		t.Fatal("proxyRouteTarget 未正确解析路由目标")
	}

	if err := c.forward(rec, req, u, nil); err != nil {
		t.Fatalf("不支持 Hijack 属于已处理完，不应返回错误: %v", err)
	}

	if rec.Code != http.StatusNotImplemented {
		t.Errorf("Code = %d, 期望 501", rec.Code)
	}
}

func TestProxySetResolve(t *testing.T) {
	site := config.Site{
		Proxy: map[string]config.SiteProxy{
			"default": {Protocols: []string{"http1"}},
			"legacy":  {Protocols: []string{"http1"}},
		},
	}
	ps, err := newProxySet(site.Proxy, nil)
	if err != nil {
		t.Fatalf("newProxySet: %v", err)
	}
	if ps.resolve("legacy") == nil {
		t.Error("按名字解析失败")
	}
	if ps.resolve("default") == nil {
		t.Error("按名字解析失败")
	}
	if ps.resolve("") == nil {
		t.Error("按名字解析失败")
	}
	if ps.resolve("err") != nil {
		t.Error("空名字不存在，应该返回nil")
	}
}

func TestProxySetCloseClosesAll(t *testing.T) {
	rt := &countingRoundTripper{}
	ps := &proxySet{
		byName: map[string]*proxyClient{
			"a": {name: "a", rt: rt},
			"b": {name: "b", rt: rt},
		},
	}
	ps.close()
	if got := rt.closes.Load(); got != 2 {
		t.Errorf("CloseIdleConnections 调用次数 = %d, 期望 2", got)
	}
}

type noopRoundTripper struct{}

func (noopRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("noop")
}

type countingRoundTripper struct {
	closes atomic.Int32
}

func (c *countingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("noop")
}

func (c *countingRoundTripper) CloseIdleConnections() { c.closes.Add(1) }

func TestProxyClientForward_Trailers(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "X-End")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "body")
		w.Header().Set("X-End", "done")
	}))
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{})
	rec := doForward(t, c, upstream.URL+"/x", httptest.NewRequest("GET", "http://site.example/x", nil), nil)

	if rec.Code != http.StatusOK || rec.Body.String() != "body" {
		t.Fatalf("响应异常: code=%d body=%q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Trailer"); !strings.Contains(got, "X-End") {
		t.Errorf("未声明 Trailer: %q", got)
	}
	if got := rec.Result().Trailer.Get("X-End"); got != "done" {
		t.Errorf("Trailer 未回填: %+v", rec.Result().Trailer)
	}
}

func TestProxyClientForward_MaxBodySize(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{MaxBodySize: 1024})
	req := httptest.NewRequest("POST", "http://site.example/x", strings.NewReader(strings.Repeat("a", 64*1024)))
	rec := doForward(t, c, upstream.URL+"/x", req, nil)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("请求体超限应 413，得到 %d", rec.Code)
	}
}

func TestProxyClientForward_FixedAddr(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	c := newTestProxy(t, config.SiteProxy{
		Addr:   strings.TrimPrefix(upstream.URL, "http://"),
		Scheme: "http",
	})
	// RePath 里的主机应被 Addr 覆盖。
	rec := doForward(t, c, "http://ignored.invalid/x", httptest.NewRequest("GET", "http://site.example/x", nil), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Code = %d, 期望 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "path=/x") {
		t.Errorf("固定上游转发异常: %s", rec.Body.String())
	}
}

func TestServeHTTP_ForwardToExternalURL(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	g := NewGroup()
	defer g.Close()

	cSite := config.Site{
		Status:    true,
		Identity:  "example",
		Host:      []string{"site.example"},
		Directory: config.SiteDirectory{Root: t.TempDir()},
		Proxy: map[string]config.SiteProxy{
			"a": {},
		},
		Forward: map[string]config.SiteForwards{
			"site.example": {List: []config.SiteForward{
				{Status: true, Path: []string{"^/api/(.*)$"}, RePath: upstream.URL + "/$1", End: true, Proxy: "a"},
			}},
		},
	}
	g.updateSitePoolAdd(cSite)

	rec := httptest.NewRecorder()
	g.serveHTTP(rec, httptest.NewRequest("GET", "http://site.example/api/v1?a=1&b=2", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("Code = %d, 期望 200（旧实现会返回 200 空响应）", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "path=/v1") {
		t.Errorf("路径重写未生效: %s", body)
	}
	if !strings.Contains(body, "query=a=1&b=2") {
		t.Errorf("查询串丢失: %s", body)
	}
	if !strings.Contains(body, "host="+strings.TrimPrefix(upstream.URL, "http://")) {
		t.Errorf("Host 未改为上游: %s", body)
	}
}

func TestServeHTTP_ForwardWithoutEnd(t *testing.T) {
	upstream := httptest.NewServer(echoUpstream())
	defer upstream.Close()

	g := NewGroup()
	defer g.Close()

	cSite := config.Site{
		Status:    true,
		Identity:  "example",
		Host:      []string{"site.example"},
		Directory: config.SiteDirectory{Root: t.TempDir()},
		Forward: map[string]config.SiteForwards{
			"site.example": {List: []config.SiteForward{
				// End=false 但重写出绝对 URL，也应走转发而不是静态文件
				{Status: true, Path: []string{"^/ext/(.*)$"}, RePath: upstream.URL + "/$1"},
			}},
		},
	}
	g.updateSitePoolAdd(cSite)

	rec := httptest.NewRecorder()
	g.serveHTTP(rec, httptest.NewRequest("GET", "http://site.example/ext/v1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "path=/v1") {
		t.Errorf("End=false 的绝对 URL 未转发: code=%d body=%q", rec.Code, rec.Body.String())
	}
}
