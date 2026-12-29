package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/456vv/vweb/v3/proxy"
	"github.com/456vv/vweb/v3/server/config"
)

// startEchoTCP 启动一个回显 TCP 服务，返回 host:port。
func startEchoTCP(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()
	return ln.Addr().String()
}

// startConnectProxy 启动一个最小的 HTTP CONNECT 代理，返回 host:port。
func startConnectProxy(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				req, err := http.ReadRequest(br)
				if err != nil || req.Method != http.MethodConnect {
					return
				}
				up, err := net.Dial("tcp", req.Host)
				if err != nil {
					_, _ = io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\n\r\n")
					return
				}
				defer up.Close()
				if _, err := io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
					return
				}
				go func() { _, _ = io.Copy(up, br) }()
				_, _ = io.Copy(c, up)
			}(c)
		}
	}()
	return ln.Addr().String()
}

// readTunnelHead 读掉响应头，返回状态码。
func readTunnelHead(t *testing.T, br *bufio.Reader) int {
	t.Helper()
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		t.Fatalf("读响应头失败: %v", err)
	}
	return resp.StatusCode
}

func TestNewTunnelDialerDirect(t *testing.T) {
	target := startEchoTCP(t)
	d, err := newTunnelDialer(&config.SiteProxy{})
	if err != nil {
		t.Fatalf("newTunnelDialer: %v", err)
	}
	conn, err := d.DialContext(context.Background(), target)
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping\n")); err != nil {
		t.Fatalf("写失败: %v", err)
	}
	buf := make([]byte, 16)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("读失败: %v", err)
	}
	if got := string(buf[:n]); got != "ping\n" {
		t.Errorf("回显 = %q, 期望 ping", got)
	}
}

func TestTunnelDialerViaHTTPProxy(t *testing.T) {
	target := startEchoTCP(t)
	proxyAddr := startConnectProxy(t)

	d, err := newTunnelDialer(&config.SiteProxy{
		ProxyURL:           "http://" + proxyAddr,
		ProxyConnectHeader: http.Header{"X-Tunnel-Token": []string{"t"}},
	})
	if err != nil {
		t.Fatalf("newTunnelDialer: %v", err)
	}
	conn, err := d.DialContext(context.Background(), target)
	if err != nil {
		t.Fatalf("经代理 DialContext: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("via-proxy\n")); err != nil {
		t.Fatalf("写失败: %v", err)
	}
	buf := make([]byte, 32)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("读失败: %v", err)
	}
	if got := string(buf[:n]); got != "via-proxy\n" {
		t.Errorf("回显 = %q, 期望 via-proxy", got)
	}
}

// tcp:// 重写目标必须走裸隧道，而不是 HTTP 转发（旧实现会 502）。
func TestServeHTTP_ForwardTunnelTarget(t *testing.T) {
	target := startEchoTCP(t)

	g := NewGroup()
	defer g.Close()

	cSite := config.Site{
		Status:    true,
		Identity:  "tunnel",
		Host:      []string{"site.example"},
		Directory: config.SiteDirectory{Root: t.TempDir()},
		Forward: map[string]config.SiteForwards{
			"site.example": {List: []config.SiteForward{
				{Status: true, Path: []string{"^/tun$"}, RePath: "tcp://" + target, End: true},
			}},
		},
	}
	g.updateSitePoolAdd(cSite)

	srv := httptest.NewServer(http.HandlerFunc(g.serveHTTP))
	defer srv.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("连接测试服务器失败: %v", err)
	}
	defer conn.Close()

	// 请求头之后立刻跟一段数据：这段会被 Go 读进缓冲区，隧道必须先转交给上游。
	if _, err := io.WriteString(conn, "GET /tun HTTP/1.1\r\nHost: site.example\r\n\r\nEARLY-DATA"); err != nil {
		t.Fatalf("写请求失败: %v", err)
	}

	br := bufio.NewReader(conn)
	if code := readTunnelHead(t, br); code != http.StatusOK {
		t.Fatalf("隧道握手 code = %d, 期望 200", code)
	}

	got := make([]byte, len("EARLY-DATA"))
	if _, err := io.ReadFull(br, got); err != nil {
		t.Fatalf("读回缓冲数据失败: %v", err)
	}
	if string(got) != "EARLY-DATA" {
		t.Errorf("缓冲区数据丢失: %q", got)
	}

	if _, err := io.WriteString(conn, "hello\n"); err != nil {
		t.Fatalf("隧道写失败: %v", err)
	}
	echo := make([]byte, len("hello\n"))
	if _, err := io.ReadFull(br, echo); err != nil {
		t.Fatalf("隧道读失败: %v", err)
	}
	if string(echo) != "hello\n" {
		t.Errorf("隧道回显 = %q, 期望 hello", echo)
	}
}

// CONNECT 网关：启用 + 白名单命中 → 隧道打通。
func TestServeConnectTunnel(t *testing.T) {
	target := startEchoTCP(t)

	g := NewGroup()
	defer g.Close()

	pc, err := newProxyClient("default", config.SiteProxy{})
	if err != nil {
		t.Fatalf("newProxyClient: %v", err)
	}
	g.def.Store(&proxySet{byName: map[string]*proxyClient{"default": pc}})
	g.connect.Store(&[]config.SiteConnect{{Status: true, Allow: []string{"127.0.0.1"}, Proxy: "default"}})

	srv := httptest.NewServer(http.HandlerFunc(g.serveHTTP))
	defer srv.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("连接测试服务器失败: %v", err)
	}
	defer conn.Close()

	// CONNECT 头 + 立即发送的数据：验证 Hijack 缓冲残留被转交。
	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\nPIPELINED", target, target); err != nil {
		t.Fatalf("写 CONNECT 失败: %v", err)
	}

	br := bufio.NewReader(conn)
	if code := readTunnelHead(t, br); code != http.StatusOK {
		t.Fatalf("CONNECT code = %d, 期望 200", code)
	}
	got := make([]byte, len("PIPELINED"))
	if _, err := io.ReadFull(br, got); err != nil {
		t.Fatalf("读回流水线数据失败: %v", err)
	}
	if string(got) != "PIPELINED" {
		t.Errorf("流水线数据 = %q, 期望 PIPELINED", got)
	}

	if _, err := io.WriteString(conn, "tunnel\n"); err != nil {
		t.Fatalf("隧道写失败: %v", err)
	}
	echo := make([]byte, len("tunnel\n"))
	if _, err := io.ReadFull(br, echo); err != nil {
		t.Fatalf("隧道读失败: %v", err)
	}
	if string(echo) != "tunnel\n" {
		t.Errorf("隧道回显 = %q, 期望 tunnel", echo)
	}
}

// CONNECT 网关：Proxy 指定名不存在 → 502，不回落到默认出口。
func TestServeConnectUnknownProxy(t *testing.T) {
	target := startEchoTCP(t)

	g := NewGroup()
	defer g.Close()

	pc, err := newProxyClient("d", config.SiteProxy{})
	if err != nil {
		t.Fatalf("newProxyClient: %v", err)
	}
	g.def.Store(&proxySet{byName: map[string]*proxyClient{"": pc}})
	g.connect.Store(&[]config.SiteConnect{{Status: true, Allow: []string{"127.0.0.1"}, Proxy: "ghost"}})

	srv := httptest.NewServer(http.HandlerFunc(g.serveHTTP))
	defer srv.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("连接测试服务器失败: %v", err)
	}
	defer conn.Close()

	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", target, target); err != nil {
		t.Fatalf("写 CONNECT 失败: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if code := readTunnelHead(t, bufio.NewReader(conn)); code != http.StatusBadGateway {
		t.Errorf("code = %d, 期望 502", code)
	}
}

func TestServeConnectDenied(t *testing.T) {
	target := startEchoTCP(t)

	g := NewGroup()
	defer g.Close()
	pc, err := newProxyClient("default", config.SiteProxy{})
	if err != nil {
		t.Fatalf("newProxyClient: %v", err)
	}
	g.def.Store(&proxySet{byName: map[string]*proxyClient{"default": pc}})
	// Status 开启但白名单为空：默认全部拒绝（避免成为开放代理）。
	g.connect.Store(&[]config.SiteConnect{{Status: true}})

	srv := httptest.NewServer(http.HandlerFunc(g.serveHTTP))
	defer srv.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("连接测试服务器失败: %v", err)
	}
	defer conn.Close()

	if _, err := fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\n\r\n", target); err != nil {
		t.Fatalf("写 CONNECT 失败: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if code := readTunnelHead(t, bufio.NewReader(conn)); code != http.StatusForbidden {
		t.Errorf("code = %d, 期望 403", code)
	}
}

// CONNECT 网关：客户端 IP 准入（ClientAllow/ClientDeny）与目标准入是两条独立的链。
func TestServeConnectClientRule(t *testing.T) {
	g := NewGroup()
	defer g.Close()

	call := func(remoteAddr string) *httptest.ResponseRecorder {
		r := &http.Request{
			Method:     http.MethodConnect,
			Host:       "example.com:443",
			URL:        &url.URL{},
			RemoteAddr: remoteAddr,
			Header:     http.Header{},
		}
		rr := httptest.NewRecorder()
		g.serveHTTP(rr, r)
		return rr
	}

	// 目标全放行、客户端仅限内网：命中的客户端应走到拨号阶段，
	// Proxy 名 "ghost" 未配置 → 502（而不是 403），可用于区分是哪条链拒绝。
	g.connect.Store(&[]config.SiteConnect{{
		Status:      true,
		Proxy:       "ghost",
		Allow:       []string{"*"},
		ClientAllow: []string{"10.0.0.0/8", "192.168.*.*"},
	}})
	if rr := call("10.1.2.3:5555"); rr.Code != http.StatusBadGateway {
		t.Fatalf("内网客户端 code = %d, 期望 502（说明已通过客户端准入）", rr.Code)
	}
	if rr := call("192.168.9.9:5555"); rr.Code != http.StatusBadGateway {
		t.Fatalf("通配符命中的客户端 code = %d, 期望 502", rr.Code)
	}
	rr := call("203.0.113.9:5555")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("外部客户端 code = %d, 期望 403", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "client not allowed") {
		t.Fatalf("403 响应应说明客户端被拒, got: %q", rr.Body.String())
	}

	// 配置可信代理头后，按头里的客户端 IP 判定（而不是 RemoteAddr）。
	g.connect.Store(&[]config.SiteConnect{{
		Status:         true,
		Proxy:          "ghost",
		Allow:          []string{"*"},
		ClientDeny:     []string{"203.0.113.0/24"},
		ClientIPHeader: []string{"CF-Connecting-IP"},
	}})
	r := &http.Request{
		Method:     http.MethodConnect,
		Host:       "example.com:443",
		URL:        &url.URL{},
		RemoteAddr: "127.0.0.1:5555",
		Header:     http.Header{"Cf-Connecting-Ip": []string{"203.0.113.7"}},
	}
	rrr := httptest.NewRecorder()
	g.serveHTTP(rrr, r)
	if rrr.Code != http.StatusForbidden {
		t.Fatalf("被 ClientDeny 命中的客户端 code = %d, 期望 403", rrr.Code)
	}
}

func TestServeConnectDisabled(t *testing.T) {
	g := NewGroup()
	defer g.Close()

	srv := httptest.NewServer(http.HandlerFunc(g.serveHTTP))
	defer srv.Close()

	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatalf("连接测试服务器失败: %v", err)
	}
	defer conn.Close()

	if _, err := io.WriteString(conn, "CONNECT example.com:443 HTTP/1.1\r\n\r\n"); err != nil {
		t.Fatalf("写 CONNECT 失败: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if code := readTunnelHead(t, bufio.NewReader(conn)); code != http.StatusNotImplemented {
		t.Errorf("code = %d, 期望 501", code)
	}
}

func TestSiteConnectAllowTarget(t *testing.T) {
	cc := &config.SiteConnect{
		Status: true,
		Allow:  []string{"*.example.com", "10.0.0.0/8", "127.0.0.1", "api.internal:8443"},
		Deny:   []string{"dev.example.com"},
	}
	ok := []string{"a.example.com:443", "10.1.2.3:22", "127.0.0.1:80", "api.internal:8443"}
	for _, hp := range ok {
		if !cc.AllowTarget(hp) {
			t.Errorf("AllowTarget(%q) = false, 期望 true", hp)
		}
	}
	bad := []string{"example.com:443", "dev.example.com:443", "11.0.0.1:22", "api.internal:443", "[::1]:22"}
	for _, hp := range bad {
		if cc.AllowTarget(hp) {
			t.Errorf("AllowTarget(%q) = true, 期望 false", hp)
		}
	}
	// 未启用 / 空白名单一律拒绝。
	if (&config.SiteConnect{Allow: []string{"*"}}).AllowTarget("a.example.com:443") {
		t.Error("Status=false 时应拒绝")
	}
	if (&config.SiteConnect{Status: true}).AllowTarget("a.example.com:443") {
		t.Error("空白名单应拒绝")
	}
}

func TestProxyTunnelAuthority(t *testing.T) {
	ok := []string{"h:8080", "[::1]:8080", "127.0.0.1:443", " h:8080 "}
	for _, s := range ok {
		if _, is := proxyTunnelAuthority(s); !is {
			t.Errorf("ProxyTunnelAuthority(%q) = false, 期望 true", s)
		}
	}

	bad := []string{
		"", "h", "h:0", "h:70000", "h:abc", "h:8080/x",
		"tcp://h:8080", // CONNECT 的 authority 不带协议
		"example.com:443#x",
	}
	for _, s := range bad {
		if _, is := proxyTunnelAuthority(s); is {
			t.Errorf("ProxyTunnelAuthority(%q) = true, 期望 false", s)
		}
	}
}

func TestProxyTunnelTarget(t *testing.T) {
	ok := []struct{ in, want string }{
		{"tcp://api.internal:5432", "api.internal:5432"},
		{"TCP://api.internal:5432", "api.internal:5432"},
		{" tcp://api.internal:5432 ", "api.internal:5432"},
		{"tcp://[::1]:8080", "[::1]:8080"},
		{"tcp://10.0.0.1:22", "10.0.0.1:22"},
	}
	for _, c := range ok {
		got, is := proxyTunnelTarget(c.in)
		if !is || got != c.want {
			t.Errorf("ProxyTunnelTarget(%q) = (%q,%v), 期望 (%q,true)", c.in, got, is, c.want)
		}
	}

	bad := []string{
		"",
		"tcp://",
		"tcp://h",          // 缺端口
		"tcp://h:0",        // 端口越界
		"tcp://h:70000",    // 端口越界
		"tcp://h:abc",      // 端口非数字
		"tcp://h:8080/x",   // 带路径
		"tcp://h:8080?q=1", // 带查询串
		"tcp://h:8080#f",   // 带片段
		"http://h:8080",    // 不是隧道协议
		"ftp://h:8080",     // 不是隧道协议
		"/api/v1",          // 相对路径
		"//h:8080",         // 协议相对
		"h:8080",           // 裸 authority 不许出现在 RePath 结果里
		"127.0.0.1:8080",
	}
	for _, s := range bad {
		if got, is := proxyTunnelTarget(s); is {
			t.Errorf("ProxyTunnelTarget(%q) = (%q,true), 期望 false", s, got)
		}
	}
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
		if _, ok := proxyRouteTarget(s, ""); !ok {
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
		if _, ok := proxyRouteTarget(s, ""); ok {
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
			u, ok := proxyRouteTarget(tt.raw, tt.query)
			if tt.wantErr {
				if ok {
					t.Fatalf("期望报错，得到 %+v", u)
				}
				return
			}
			tt.check(t, u)
		})
	}
}

func mustTarget(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, ok := proxyRouteTarget(raw, "")
	if !ok {
		t.Fatalf("ParseProxyTarget(%q)", raw)
	}
	return u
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
	out, err := proxy.NewRequest(r, target, proxy.Options{HostMode: proxy.HostModeTarget, Forwarded: true})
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
	if got := out.Header.Get("X-Forwarded-Proto"); got != "http" {
		t.Errorf("X-Forwarded-Proto = %q", got)
	}
	if got := out.Header.Get("X-Forwarded-Host"); got != "site.example" {
		t.Errorf("X-Forwarded-Host = %q", got)
	}
	if out.Header.Get("Accept") != "*/*" {
		t.Errorf("业务标头丢失: %+v", out.Header)
	}

	// preserve 模式：Host 透传原站点
	outPres, err := proxy.NewRequest(r, target, proxy.Options{HostMode: proxy.HostModePreserve, Forwarded: true})
	if err != nil {
		t.Fatalf("NewProxyRequest: %v", err)
	}
	if outPres.Host != "site.example" {
		t.Errorf("Host = %q, 期望透传 site.example", outPres.Host)
	}

	// 关闭 Forwarded 时不补头
	outNoFw, err := proxy.NewRequest(r, target, proxy.Options{HostMode: proxy.HostModeTarget, Forwarded: false})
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
