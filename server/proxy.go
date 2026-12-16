package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/456vv/vweb/v3/proxy"
	"github.com/456vv/vweb/v3/server/config"
)

// proxyNameConfigured 判断名字是否在配置 map 中显式出现（与 newProxySet 的 TrimSpace
// 规范化一致：配置键 " default " 也会被识别为 "default"）。
func proxyNameConfigured(m map[string]config.SiteProxy, name string) bool {
	if _, ok := m[name]; ok {
		return true
	}
	for k := range m {
		if strings.TrimSpace(k) == name {
			return true
		}
	}
	return false
}

// proxyClient 一个已构建好的上游客户端；发布后只读，可被并发使用。
type proxyClient struct {
	name   string
	rt     http.RoundTripper
	conf   config.SiteProxy
	logger func(format string, args ...any)
	tun    *tunnelDialer // 隧道拨号器；构建成功的客户端恒非 nil（配置无独立 Tunnel 开关，隧道能力由 ProxyURL 决定）
}

func newProxyClient(name string, conf config.SiteProxy) (*proxyClient, error) {
	rt, err := conf.ConfigProxyTransport()
	if err != nil {
		return nil, fmt.Errorf("server: 代理 %q 配置无效: %w", name, err)
	}
	c := &proxyClient{name: name, rt: rt, conf: conf}
	if c.tun, err = newTunnelDialer(&conf); err != nil {
		return nil, fmt.Errorf("server: 代理 %q 隧道配置无效: %w", name, err)
	}
	return c, nil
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
	if c, ok := T.byName[name]; ok && c != nil {
		return c
	}
	if name == "" {
		return T.def
	}
	return nil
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

		if c, ok := c.rt.(interface{ CloseIdleConnections() }); ok {
			c.CloseIdleConnections()
		}
	}
	closeOne(T.def)
	for _, c := range T.byName {
		closeOne(c)
	}
}

// newProxySet 构建站点级代理集合。
func newProxySet(siteProxy map[string]config.SiteProxy, logf func(format string, args ...any)) (*proxySet, error) {
	ps := &proxySet{byName: make(map[string]*proxyClient, len(siteProxy))}
	var errs []error
	for name, conf := range siteProxy {
		c, err := newProxyClient(name, conf)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		c.logger = logf
		ps.byName[name] = c
	}
	var err error
	ps.def, err = newProxyClient("", config.SiteProxy{})
	if err != nil {
		errs = append(errs, err)
	}

	return ps, errors.Join(errs...)
}

// updateConnectProxy 构建 Group 级默认代理集合（来自 Sites.Public.Proxy）。
func (T *Group) updateConnectProxy(pub map[string]config.SiteProxy) *proxySet {
	ps, err := newProxySet(pub, T.errorf)
	if err != nil {
		T.errorf("server: 公共 Proxy 配置存在错误：%v\n", err)
	}
	return T.def.Swap(ps)
}

// forward 把请求转发到 target（RePath 重写出的绝对 URL）。
//
// 已写出的 5xx 响应不会返回错误（原因已记录日志）；返回错误表示
// 写响应失败或升级通道无法建立，由调用方记录。
func (c *proxyClient) forward(rw http.ResponseWriter, r *http.Request, u *url.URL, site *config.Site) error {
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

	out, err := proxy.NewRequest(r, u, proxy.Options{
		HostMode:  c.conf.HostModeValue(),
		Forwarded: c.conf.ForwardedValue(),
		ReqHeader: c.conf.ProxyConnectHeader,
	})
	if err != nil {
		c.writeError(rw, site, err.Error(), http.StatusBadGateway)
		return nil
	}

	resp, err := c.rt.RoundTrip(out)
	if err != nil {
		code := proxy.ProxyStatus(err, r.Context())
		if code == 499 {
			// 客户端已断开：不再写响应，只记日志。
			// c.log("客户端提前断开 target=%s: %v", u.String(), err)
			return nil
		}
		//c.log("上游请求失败 target=%s: %v", u.String(), err)
		c.writeError(rw, site, err.Error(), code)
		return nil
	}
	defer resp.Body.Close()

	if err := proxy.WriteResponse(rw, resp); err != nil {
		//c.log("写回响应失败 target=%s: %v", u.String(), err)
		return err
	}
	return nil
}

// writeError 写出 5xx，按配置决定是否使用站点错误页。
func (c *proxyClient) writeError(rw http.ResponseWriter, site *config.Site, err string, code int) {
	msg := http.StatusText(code)
	if code == 499 {
		msg = "Client Closed Request"
	}
	if err != "" {
		msg += ": " + err
	}

	var (
		rootDir   string
		errorPage map[string]string
	)
	if site != nil && c.conf.ErrorPageEnabled {
		rootDir = site.Directory.Root
		errorPage = site.ErrorPage
	}
	if herr := httpError(rw, rootDir, errorPage, msg, code); herr != nil {
		c.log("写错误页失败 code=%d: %v", code, herr)
	}
}

// forwardUpgrade 处理 101 升级（WebSocket 等）：接管客户端连接后与上游双向透传。
func (c *proxyClient) forwardUpgrade(rw http.ResponseWriter, r *http.Request, u *url.URL, site *config.Site) error {
	hj, ok := rw.(http.Hijacker)
	if !ok {
		c.writeError(rw, site, "Not supported Hijacker", http.StatusNotImplemented)
		return nil
	}
	conn, bufrw, err := hj.Hijack()
	if err != nil {
		c.writeError(rw, site, "Not supported Hijacker", http.StatusNotImplemented)
		return nil
	}
	defer conn.Close()

	out, err := proxy.NewRequest(r, u, proxy.Options{
		HostMode:  c.conf.HostModeValue(),
		Forwarded: c.conf.ForwardedValue(),
		ReqHeader: c.conf.ProxyConnectHeader,
	})
	if err != nil {
		writeRawStatus(bufrw, http.StatusBadGateway, "Bad Gateway")
		return nil
	}
	// 升级请求必须保留这两个逐跳标头，否则上游不会回 101。
	out.Header.Set("Connection", "Upgrade")
	out.Header.Set("Upgrade", r.Header.Get("Upgrade"))

	resp, err := c.rt.RoundTrip(out)
	if err != nil {
		code := proxy.ProxyStatus(err, r.Context())
		if code == 499 {
			return nil
		}
		//c.log("升级请求失败 target=%s: %v", u.String(), err)
		writeRawStatus(bufrw, code, "")
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		writeRawStatus(bufrw, resp.StatusCode, "")
		return nil
	}

	up, ok := resp.Body.(io.ReadWriteCloser)
	if !ok {
		writeRawStatus(bufrw, http.StatusBadGateway, "upstream body is not writable")
		return nil
	}

	if err := writeSwitchingProtocols(bufrw, resp); err != nil {
		up.Close()
		return err
	}
	if err := bufrw.Flush(); err != nil {
		up.Close()
		return err
	}

	idle := c.conf.DataTimeoutValue()
	linger := c.conf.HalfCloseTimeoutValue()
	if err := pipeUpgrade(bufrw, conn, up, idle, linger); err != nil {
		c.log("升级连接半关闭未传播（静默 %v 后强制收尾）: %v", linger, err)
	}
	return nil
}

// tunnel 把客户端连接与 hostport 上游打通，之后双向透传裸字节。
//
// 两个入口共用：
//   - 客户端发来 CONNECT（r.Method == http.MethodConnect），hostport 来自 authority；
//   - 转发规则把路径重写成 tcp://host:port（r.Method 任意）。
//
// 约定与 forward/forwardUpgrade 一致：返回 nil 表示"该请求已处理完"
// （包括已经写出 4xx/5xx 的情况）；返回 error 只表示接管连接后的写失败。
func (c *proxyClient) tunnel(rw http.ResponseWriter, r *http.Request, hostport string, site *config.Site) error {
	if c == nil || c.tun == nil {
		c.writeError(rw, site, "The tunnel not in use", http.StatusBadGateway)
		return errors.New("代理客户端未启用隧道")
	}
	if hostport == "" {
		c.writeError(rw, site, "The tunnel address is empty", http.StatusBadRequest)
		return errors.New("隧道目标地址为空")
	}

	// 能力检查（此时还没接管连接，可以用正常 ResponseWriter 回错误）。
	hj, ok := rw.(http.Hijacker)
	if !ok {
		// h2/h3 客户端既没有 Hijack，也没有 RFC 8441 extended CONNECT。
		c.writeError(rw, site, "Not supported Hijacker", http.StatusNotImplemented)
		return nil
	}

	// 先拨上游再接管客户端：拨号失败还能用正常 ResponseWriter 回 502/504；
	// 若先 Hijack，失败后只能手写裸状态行，错误页与日志都会退化。
	ctx := r.Context()
	if to := c.conf.DialTimeoutValue(); to > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, to)
		defer cancel()
	}
	up, err := c.tun.DialContext(ctx, hostport)
	if err != nil {
		code := proxy.ProxyStatus(err, r.Context())
		if code == 499 { // 客户端已断开，写不出也不该写
			return nil
		}
		c.writeError(rw, site, "Bad Gateway", code)
		return err
	}
	defer up.Close() // 兜底，正常路径由 pipeTunnel 关闭

	conn, bufrw, err := hj.Hijack()
	if err != nil {
		c.writeError(rw, site, "Not supported Hijacker", http.StatusNotImplemented)
		return nil
	}
	defer conn.Close()

	// CONNECT 与 tcp:// 重写用同一语义：回了 200 之后全是裸字节。
	if err := writeEstablished(bufrw); err != nil {
		return err
	}

	// 不要将bufrw.Reader 改成 conn，否则数据不完整
	idle := c.conf.DataTimeoutValue()
	linger := c.conf.HalfCloseTimeoutValue()
	if err := pipeTunnel(bufrw.Reader, conn, up, idle, linger); err != nil {
		c.log("隧道 %s 半关闭未传播（静默 %v 后强制收尾）: %v", hostport, linger, err)
	}
	return nil
}

// writeEstablished 向已接管的连接写 200，之后全部是隧道字节。
func writeEstablished(bufrw *bufio.ReadWriter) error {
	if _, err := io.WriteString(bufrw, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return err
	}
	return bufrw.Flush()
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
