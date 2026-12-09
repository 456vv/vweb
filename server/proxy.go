package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/456vv/vweb/v3"
	"github.com/456vv/vweb/v3/server/config"
)

// defaultProxyName 是站点 Proxy 集合里的默认条目名。
const defaultProxyName = "default"

// proxyClient 一个已构建好的上游客户端；发布后只读，可被并发使用。
type proxyClient struct {
	name   string
	rt     vweb.ProxyTransport
	conf   config.SiteProxy
	logger func(format string, args ...any)
}

func newProxyClient(name string, conf config.SiteProxy) (*proxyClient, error) {
	rt, err := conf.ConfigProxyTransport()
	if err != nil {
		return nil, fmt.Errorf("server: 代理 %q 配置无效: %w", name, err)
	}
	return &proxyClient{name: name, rt: rt, conf: conf}, nil
}

func (c *proxyClient) log(format string, args ...any) {
	if c == nil || c.logger == nil {
		return
	}
	c.logger(format, args...)
}

// proxySet 是一个站点可用的上游客户端集合。
type proxySet struct {
	def    *proxyClient
	byName map[string]*proxyClient
}

// resolve 按名字取客户端；名字为空或未注册时回落到默认。
func (T *proxySet) resolve(name string) *proxyClient {
	if T == nil {
		return nil
	}
	if name != "" {
		if c, ok := T.byName[name]; ok && c != nil {
			return c
		}
	}
	return T.def
}

// close 回收集合内所有客户端的空闲连接。
func (T *proxySet) close() {
	if T == nil {
		return
	}
	seen := make(map[*proxyClient]struct{}, len(T.byName)+1)
	closeOne := func(c *proxyClient) {
		if c == nil {
			return
		}
		if _, ok := seen[c]; ok {
			return
		}
		seen[c] = struct{}{}
		vweb.ProxyCloseIdle(c.rt)
	}
	closeOne(T.def)
	for _, c := range T.byName {
		closeOne(c)
	}
}

// newProxySet 构建站点级代理集合。
//
//   - 站点未配置 Proxy 时直接沿用 fb（可为 nil）。
//   - 单个条目构建失败只记录错误并跳过，不影响其它条目。
//   - 默认条目缺失或构建失败时回落到 fb.def；仍为空则构造内置默认，
//     保证站点在没写 Proxy 配置时也能转发。
func newProxySet(cSite config.Site, fb *proxySet, logf func(format string, args ...any)) (*proxySet, error) {
	if len(cSite.Proxy) == 0 {
		if fb != nil {
			return fb, nil
		}
		// 没有可用的回退时构造内置默认，保证"重写到绝对 URL"始终能转发。
		c, err := newProxyClient(defaultProxyName, config.SiteProxy{})
		if err != nil {
			return nil, err
		}
		c.logger = logf
		return &proxySet{def: c, byName: map[string]*proxyClient{defaultProxyName: c}}, nil
	}

	ps := &proxySet{byName: make(map[string]*proxyClient, len(cSite.Proxy))}
	var errs []error
	for name, conf := range cSite.Proxy {
		name = strings.TrimSpace(name)
		if name == "" {
			errs = append(errs, errors.New("server: Proxy 配置出现空名字，已跳过"))
			continue
		}
		c, err := newProxyClient(name, conf)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		c.logger = logf
		ps.byName[name] = c
		if name == defaultProxyName {
			ps.def = c
		}
	}

	if ps.def == nil && fb != nil {
		ps.def = fb.def
	}
	if ps.def == nil {
		c, err := newProxyClient(defaultProxyName, config.SiteProxy{})
		if err != nil {
			errs = append(errs, err)
		} else {
			c.logger = logf
			ps.def = c
			ps.byName[defaultProxyName] = c
		}
	}

	return ps, errors.Join(errs...)
}

// updateDefaultProxy 构建 Group 级默认代理集合（来自 Sites.Public.Proxy）。
//
// 站点未配置 Proxy 时，转发规则会回退到这个集合；公共配置里没有可用条目时
// 会退化为内置默认（DefaultTransport 语义 + http1/http2），保证转发始终可用。
// 返回被替换掉的旧集合，由调用方在站点重新发布后再回收，缩短旧 Transport
// 仍被引用的窗口。
func (T *Group) updateDefaultProxy(pub map[string]config.SiteProxy) *proxySet {
	ps, err := newProxySet(config.Site{Proxy: pub}, nil, T.errorf)
	if err != nil {
		T.errorf("server: 公共 Proxy 配置存在错误：%v\n", err)
	}
	if ps == nil {
		c, cerr := newProxyClient(defaultProxyName, config.SiteProxy{})
		if cerr != nil {
			T.errorf("server: 默认代理构建失败：%v\n", cerr)
			return nil
		}
		c.logger = T.errorf
		ps = &proxySet{def: c, byName: map[string]*proxyClient{defaultProxyName: c}}
	}
	return T.def.Swap(ps)
}

// forward 把请求转发到 target（RePath 重写出的绝对 URL）。
//
// 已写出的 5xx 响应不会返回错误（原因已记录日志）；返回错误表示
// 写响应失败或升级通道无法建立，由调用方记录。
func (c *proxyClient) forward(rw http.ResponseWriter, r *http.Request, target string, site *config.Site) error {
	u, err := vweb.ProxyParseTarget(target, r.URL.RawQuery)
	if err != nil {
		c.log("转发目标无效 target=%q: %v", target, err)
		c.writeError(rw, site, err, http.StatusBadGateway)
		return nil
	}

	// 固定上游模式：Addr 非空时覆盖目标主机。
	if addr := strings.TrimSpace(c.conf.Addr); addr != "" {
		u.Host = addr
	}
	if s := strings.TrimSpace(c.conf.Scheme); s != "" {
		u.Scheme = strings.ToLower(s)
	}

	if isUpgradeRequest(r) {
		return c.forwardUpgrade(rw, r, u, site)
	}

	if c.conf.MaxBodySize > 0 && r.Body != nil {
		r.Body = http.MaxBytesReader(rw, r.Body, c.conf.MaxBodySize)
	}

	out, err := vweb.NewProxyRequest(r, u, vweb.ProxyOptions{
		HostMode:  c.conf.HostModeValue(),
		Forwarded: c.conf.ForwardedValue(),
		Proto:     requestScheme(r),
	})
	if err != nil {
		c.writeError(rw, site, err, http.StatusBadGateway)
		return nil
	}

	resp, err := c.rt.RoundTrip(out)
	if err != nil {
		code := vweb.ProxyStatus(err, r.Context())
		if code == 499 {
			// 客户端已断开：不再写响应，只记日志。
			c.log("客户端提前断开 target=%s: %v", u.String(), err)
			return nil
		}
		c.log("上游请求失败 target=%s: %v", u.String(), err)
		c.writeError(rw, site, err, code)
		return nil
	}
	defer resp.Body.Close()

	if err := vweb.ProxyWriteResponse(rw, resp); err != nil {
		c.log("写回响应失败 target=%s: %v", u.String(), err)
		return err
	}
	return nil
}

// writeError 写出 5xx，按配置决定是否使用站点错误页。
func (c *proxyClient) writeError(rw http.ResponseWriter, site *config.Site, err error, code int) {
	msg := http.StatusText(code)
	if code == 499 {
		msg = "Client Closed Request"
	}
	if err != nil {
		msg += ": " + err.Error()
	}

	var (
		rootDir   string
		errorPage map[string]string
	)
	if site != nil && c.conf.ErrorPageEnabled() {
		rootDir = site.Directory.Root
		errorPage = site.ErrorPage
	}
	if herr := httpError(rw, rootDir, errorPage, msg, code); herr != nil {
		c.log("写错误页失败 code=%d: %v", code, herr)
	}
}

// forwardUpgrade 处理 101 升级（WebSocket 等）：接管客户端连接后与上游双向透传。
func (c *proxyClient) forwardUpgrade(rw http.ResponseWriter, r *http.Request, u *url.URL, _ *config.Site) error {
	hj, ok := rw.(http.Hijacker)
	if !ok {
		return errors.New("server: 当前 ResponseWriter 不支持 Hijack，无法转发升级请求")
	}
	conn, bufrw, err := hj.Hijack()
	if err != nil {
		return fmt.Errorf("server: Hijack 失败: %w", err)
	}
	defer conn.Close()

	out, err := vweb.NewProxyRequest(r, u, vweb.ProxyOptions{
		HostMode:  c.conf.HostModeValue(),
		Forwarded: c.conf.ForwardedValue(),
		Proto:     requestScheme(r),
	})
	if err != nil {
		_ = writeRawStatus(bufrw, http.StatusBadGateway, "Bad Gateway")
		return nil
	}
	// 升级请求必须保留这两个逐跳标头，否则上游不会回 101。
	out.Header.Set("Connection", "Upgrade")
	out.Header.Set("Upgrade", r.Header.Get("Upgrade"))

	resp, err := c.rt.RoundTrip(out)
	if err != nil {
		code := vweb.ProxyStatus(err, r.Context())
		if code == 499 {
			return nil
		}
		c.log("升级请求失败 target=%s: %v", u.String(), err)
		_ = writeRawStatus(bufrw, code, http.StatusText(code))
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		// 上游拒绝升级：只回状态码，避免在已接管的连接上重建 ResponseWriter。
		_ = writeRawStatus(bufrw, resp.StatusCode, "")
		return nil
	}

	up, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		_ = writeRawStatus(bufrw, http.StatusBadGateway, "upstream body is not writable")
		return nil
	}

	if err := writeSwitchingProtocols(bufrw, resp); err != nil {
		_ = up.Close()
		return err
	}
	if err := bufrw.Flush(); err != nil {
		_ = up.Close()
		return err
	}

	// 双向透传：任一方向结束就关闭两端，让另一个方向尽快退出。
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(up, conn)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(conn, up)
		done <- struct{}{}
	}()

	<-done
	_ = up.Close()
	_ = conn.Close()
	<-done
	return nil
}

// writeRawStatus 直接向已接管的连接写一个无 body 的状态行。
func writeRawStatus(bufrw *bufio.ReadWriter, code int, text string) error {
	if code <= 0 {
		code = http.StatusBadGateway
	}
	if text == "" {
		text = http.StatusText(code)
	}
	if _, err := fmt.Fprintf(bufrw, "HTTP/1.1 %d %s\r\nConnection: close\r\nContent-Length: 0\r\n\r\n", code, text); err != nil {
		return err
	}
	return bufrw.Flush()
}

// writeSwitchingProtocols 把上游的 101 响应行与标头原样写给客户端。
func writeSwitchingProtocols(bufrw *bufio.ReadWriter, resp *http.Response) error {
	proto := resp.Proto
	if proto == "" {
		proto = "HTTP/1.1"
	}
	if _, err := fmt.Fprintf(bufrw, "%s %s\r\n", proto, resp.Status); err != nil {
		return err
	}
	for k, values := range resp.Header {
		switch strings.ToLower(k) {
		case "transfer-encoding", "content-length", "trailer", "keep-alive", "proxy-connection":
			continue
		}
		for _, v := range values {
			if _, err := fmt.Fprintf(bufrw, "%s: %s\r\n", k, v); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(bufrw, "\r\n")
	return err
}

// isUpgradeRequest 判断是否为协议升级请求（WebSocket 等）。
func isUpgradeRequest(r *http.Request) bool {
	if r == nil || r.Header.Get("Upgrade") == "" {
		return false
	}
	for _, v := range r.Header.Values("Connection") {
		for f := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(f), "upgrade") {
				return true
			}
		}
	}
	return false
}

// requestScheme 返回入站请求的协议。
func requestScheme(r *http.Request) string {
	if r != nil && r.TLS != nil {
		return "https"
	}
	return "http"
}
