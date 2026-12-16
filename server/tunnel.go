package server

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/proxy"

	"github.com/456vv/vweb/v3/server/config"
)

// tunnelDialer 打开到 host:port 的裸 TCP 隧道。
//
// 为什么不用 http.Transport：标准库只有在收到 101 协议升级时才把 resp.Body
// 换成可写体（transport.go 的 newReadWriteCloserBody），CONNECT 200 拿不到
// 可写 body；而且 Transport 的 CONNECT 是给"https 上游"内部用的，
// RoundTrip 一个 CONNECT 请求会被当成普通请求发出去。
// 所以隧道一律自己拨号：直连、HTTP 代理（自己发 CONNECT）、SOCKS5。
type tunnelDialer struct {
	dialer     *net.Dialer
	proxyURL   *url.URL    // 空 = 直连
	connectHdr http.Header // CONNECT 附加标头，来自 SiteProxy.ReqHeader
	tlsConfig  *tls.Config // 代理为 https:// 时用于连代理
}

// newTunnelDialer 按 SiteProxy 的拨号/代理/TLS 配置构造隧道拨号器。
func newTunnelDialer(conf *config.SiteProxy) (*tunnelDialer, error) {
	if conf == nil {
		return nil, errors.New("隧道配置为空")
	}

	d := &net.Dialer{
		Timeout:       conf.DialTimeoutValue(),
		KeepAlive:     conf.KeepAliveValue(),
		FallbackDelay: conf.FallbackDelayValue(),
	}

	if conf.LocalAddr != "" {
		addr := conf.LocalAddr
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "0")
		}
		la, err := net.ResolveTCPAddr("tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("隧道 LocalAddr 无法解析(%s): %w", conf.LocalAddr, err)
		}
		d.LocalAddr = la
	}

	t := &tunnelDialer{
		dialer: d,
	}

	if s := strings.TrimSpace(conf.ProxyURL); s != "" {
		p, err := url.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("隧道代理地址无效(%s): %w", s, err)
		}
		switch strings.ToLower(p.Scheme) {
		case "http", "https", "socks5", "socks5h":
		default:
			return nil, fmt.Errorf("隧道不支持的代理协议 %q（可选 http/https/socks5）", p.Scheme)
		}
		if p.Host == "" {
			return nil, fmt.Errorf("隧道代理地址缺少主机(%s)", s)
		}
		t.proxyURL = p
		if strings.EqualFold(p.Scheme, "https") {
			tlsConfig, err := conf.TLS.TLSClientConfig()
			if err != nil {
				return nil, err
			}
			if tlsConfig == nil {
				tlsConfig = &tls.Config{}
			}
			if tlsConfig.ServerName == "" {
				tlsConfig.ServerName = p.Hostname()
			}
			t.tlsConfig = tlsConfig
		}
	}

	if len(conf.ProxyConnectHeader) > 0 {
		t.connectHdr = conf.ProxyConnectHeader.Clone()
	}
	return t, nil
}

// DialContext 建立到 hostport 的隧道连接。
func (T *tunnelDialer) DialContext(ctx context.Context, hostport string) (net.Conn, error) {
	if T == nil || T.dialer == nil {
		return nil, errors.New("隧道拨号器未初始化")
	}
	if T.proxyURL == nil {
		return T.dialer.DialContext(ctx, "tcp", hostport)
	}
	switch strings.ToLower(T.proxyURL.Scheme) {
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if u := T.proxyURL.User; u != nil {
			pw, _ := u.Password()
			auth = &proxy.Auth{User: u.Username(), Password: pw}
		}
		d, err := proxy.SOCKS5("tcp", T.proxyURL.Host, auth, T.dialer)
		if err != nil {
			return nil, err
		}
		if cd, ok := d.(proxy.ContextDialer); ok {
			return cd.DialContext(ctx, "tcp", hostport)
		}
		return d.Dial("tcp", hostport)
	default: // http / https
		return T.dialViaConnect(ctx, hostport)
	}
}

// dialViaConnect 经 HTTP(S) 代理用 CONNECT 打通隧道。
func (T *tunnelDialer) dialViaConnect(ctx context.Context, hostport string) (net.Conn, error) {
	conn, err := T.dialer.DialContext(ctx, "tcp", T.proxyURL.Host)
	if err != nil {
		return nil, err
	}

	// 拨号超时只覆盖 TCP 握手：代理（或代理的 TLS）收下连接后一直不回状态行，
	// 会永久占住 fd 与协程。这里用同一个超时给整个 CONNECT 握手兜底；
	// 拿到 2xx 后必须清零，否则它会变成隧道上一条绝对的死线。
	if to := T.dialer.Timeout; to > 0 {
		conn.SetDeadline(time.Now().Add(to))
	}

	if strings.EqualFold(T.proxyURL.Scheme, "https") {
		cfg := T.tlsConfig
		if cfg == nil {
			cfg = &tls.Config{ServerName: T.proxyURL.Hostname()}
		}
		tc := tls.Client(conn, cfg)
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, err
		}
		conn = tc
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n", hostport, hostport)
	if u := T.proxyURL.User; u != nil {
		pw, _ := u.Password()
		cred := base64.StdEncoding.EncodeToString([]byte(u.Username() + ":" + pw))
		fmt.Fprintf(&sb, "Proxy-Authorization: Basic %s\r\n", cred)
	}
	for k, vs := range T.connectHdr {
		for _, v := range vs {
			fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
		}
	}
	sb.WriteString("\r\n")
	if _, err := io.WriteString(conn, sb.String()); err != nil {
		conn.Close()
		return nil, err
	}

	// 代理可能先回 1xx；拿到 2xx 后 br 里可能已经缓存了上游数据，
	// 所以返回的连接必须继续从 br 读（prefixedConn），不能直接用裸 conn。
	br := bufio.NewReader(conn)
	for {
		resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("server: 读取代理 CONNECT 响应失败: %w", err)
		}
		if resp.StatusCode >= 100 && resp.StatusCode < 200 {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			conn.Close()
			return nil, fmt.Errorf("server: 代理 CONNECT 失败: %s", resp.Status)
		}
		break
	}

	conn.SetDeadline(time.Time{}) // 握手完成：之后由 prefixedConn 的空闲截止时间接管
	return &prefixedConn{Conn: conn, r: br}, nil
}

// tunnelAct 记录整条隧道最近一次有字节进出的时间（UnixNano）。
//
// 只有"半关闭之后另一方向是否还在动"需要它：数据还在流动就一直放行，
// 真静默才收尾——收尾窗口因此不会截断正常的长传输。
// 必须经 newTunnelAct 构造；nil 表示不统计（connect 阶段的裸连接）。
type tunnelAct struct {
	nano atomic.Int64
}

func newTunnelAct() *tunnelAct {
	a := &tunnelAct{}
	a.nano.Store(time.Now().UnixNano())
	return a
}

// touch 记录一次字节进出；没读到/写出字节不算活跃，nil 安全。
func (a *tunnelAct) touch(n int) {
	if a == nil || n <= 0 {
		return
	}
	a.nano.Store(time.Now().UnixNano())
}

// silent 判断距上次字节进出是否已超过 d；nil 表示不统计，永不判定静默。
func (a *tunnelAct) silent(d time.Duration) bool {
	if a == nil {
		return false
	}
	return time.Since(time.Unix(0, a.nano.Load())) >= d
}

// prefixedConn 在每次读写前刷新截止时间：空闲超过 idle 就让 io.Copy 退出。
//
// 裸隧道不过期会长期占用 fd；用截止时间比定时器轮询更省，也不会漏回收。
type prefixedConn struct {
	net.Conn
	r    io.Reader // 已被 bufio 多读走的字节（CONNECT 响应 / Hijack 缓冲），nil = 直接读 Conn
	idle time.Duration
	act  *tunnelAct // 活跃时间统计，nil = 不统计
}

func (c *prefixedConn) Read(p []byte) (int, error) {
	if c.idle > 0 {
		c.Conn.SetReadDeadline(time.Now().Add(c.idle))
	}
	var (
		n   int
		err error
	)
	if c.r != nil {
		n, err = c.r.Read(p)
	} else {
		n, err = c.Conn.Read(p)
	}
	c.act.touch(n)
	return n, err
}

func (c *prefixedConn) Write(p []byte) (int, error) {
	if c.idle > 0 {
		c.Conn.SetWriteDeadline(time.Now().Add(c.idle))
	}
	n, err := c.Conn.Write(p)
	c.act.touch(n)
	return n, err
}

// errHalfCloseUnsupported 表示底层连接没有 CloseWrite 能力（被中间包装擦除，
// 或 net.Pipe 这类内存连接）。此时收不到 EOF 的对端只能靠收尾窗口兜底，
// 需要让调用方看见，而不是静默返回 nil。
var errHalfCloseUnsupported = errors.New("server: 底层连接不支持 CloseWrite")

// CloseWrite 传播半关闭，让对端收到 EOF 而不是 reset。
//
// 连接不具备半关闭能力时返回 errHalfCloseUnsupported：此时对端只能等
// linger 的静默收尾窗口，调用方应把它记进日志而不是无视。
func (c *prefixedConn) CloseWrite() error {
	if c == nil || c.Conn == nil {
		return errHalfCloseUnsupported
	}
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return errHalfCloseUnsupported
}

// halfClose 调用 CloseWrite，只上报"底层不支持半关闭"。
// 连接已关闭、写超时等收尾期常态错误不必污染日志。
func halfClose(c *prefixedConn) error {
	if err := c.CloseWrite(); errors.Is(err, errHalfCloseUnsupported) {
		return err
	}
	return nil
}

// watchQuiet 在任一方向结束之后盯着整条隧道还有没有字节进出：
// 只有连续 quiet 时长完全静默才硬关两端。只要数据还在走（例如上游正在推
// 大响应），就一直放行——收尾窗口不会截断正常的长传输。
// 返回的函数用于提前停止监视；quiet<=0 表示不启用（沿用旧行为：只靠 idle）。
func watchQuiet(quiet time.Duration, act *tunnelAct, kill func()) (stop func()) {
	if quiet <= 0 || act == nil || kill == nil {
		return func() {}
	}
	// 1/4 采样：最迟约 1.25*quiet 收尾（quiet<40ms 时按 10ms 采样），
	// 又不会给长窗口留常驻的高频唤醒。
	interval := quiet / 4
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	} else if interval > time.Second {
		interval = time.Second
	}

	done := make(chan struct{})
	var once sync.Once
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if act.silent(quiet) {
					kill()
					return
				}
			}
		}
	}()
	return func() { once.Do(func() { close(done) }) }
}

// tunnelRWC 给任意 io.ReadWriteCloser（101 升级后的上游体）记活跃时间：
// 它没有 net.Conn 的截止时间能力，收尾只能靠 watchQuiet 判定静默。
type tunnelRWC struct {
	io.ReadWriteCloser
	act *tunnelAct
}

func (c *tunnelRWC) Read(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(p)
	c.act.touch(n)
	return n, err
}

func (c *tunnelRWC) Write(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Write(p)
	c.act.touch(n)
	return n, err
}

// pipeTunnel 双向透传裸隧道。
//
// 任一方向结束后先 CloseWrite 传播 EOF，另一方向继续流动；若对端既不结束也
// 不再产数据（静默）超过 linger，才硬关两端。idle 是每个方向各自的读写空闲
// 上限，linger 是"半关闭之后还能静默多久"——两者都为 0 时才无限等。
//
// 返回非 nil 只表示半关闭没能传播（底层缺少 CloseWrite），供调用方记录/告警；
// 对端关闭、收尾窗口强关等收尾常态错误不回报。
func pipeTunnel(bufrw io.Reader, conn, up net.Conn, idle, linger time.Duration) error {
	act := newTunnelAct()
	cConn := &prefixedConn{Conn: conn, r: bufrw, idle: idle, act: act}
	uConn := &prefixedConn{Conn: up, idle: idle, act: act}

	var (
		wg   sync.WaitGroup
		errs [2]error
		done = make(chan struct{}, 2)
	)
	wg.Go(func() {
		io.Copy(uConn, cConn)
		done <- struct{}{} // 先让收尾窗口开始计时，再做可能阻塞的半关闭
		errs[0] = halfClose(uConn)
	})
	wg.Go(func() {
		io.Copy(cConn, uConn)
		done <- struct{}{}
		errs[1] = halfClose(cConn)
	})

	<-done // 第一个方向结束：EOF 已经传出去了
	stop := watchQuiet(linger, act, func() {
		uConn.Close()
		cConn.Close()
	})
	<-done // 第二个方向结束，或收尾窗口到期被硬关
	stop()
	wg.Wait()
	uConn.Close()
	cConn.Close()
	return errors.Join(errs[0], errs[1])
}

// pipeUpgrade 双向透传 101 升级连接（WebSocket 等）。
//
// up 只是 io.ReadWriteCloser：既没有半关闭也没有截止时间，所以只有客户端侧能
// 传播 EOF。任一侧结束后进入静默收尾窗口：数据还在流动就不打扰，静默超过
// linger 才硬关两端——不泄漏，也不立刻砍掉在途数据。
func pipeUpgrade(bufrw *bufio.ReadWriter, conn net.Conn, up io.ReadWriteCloser, idle, linger time.Duration) error {
	act := newTunnelAct()
	var cr io.Reader
	if bufrw != nil {
		cr = bufrw.Reader
	}
	cConn := &prefixedConn{Conn: conn, r: cr, idle: idle, act: act}
	uConn := &tunnelRWC{ReadWriteCloser: up, act: act}

	var (
		wg   sync.WaitGroup
		errC error
		done = make(chan struct{}, 2)
	)
	wg.Go(func() {
		io.Copy(uConn, cConn)
		done <- struct{}{}
	})
	wg.Go(func() {
		io.Copy(cConn, uConn)
		done <- struct{}{}
		errC = halfClose(cConn)
	})

	<-done
	stop := watchQuiet(linger, act, func() {
		up.Close()
		cConn.Close()
	})
	<-done
	stop()
	wg.Wait()
	up.Close()
	cConn.Close()
	return errC
}

// proxyTunnelAuthority 判断 CONNECT 的 authority（请求行 host:port）是否为合法隧道目标。
//
// 这里是唯一允许裸 host:port 的地方：CONNECT 的请求行本来就是 authority 形式。
// 必须带端口——CONNECT 不带端口无法确定目标服务。
func proxyTunnelAuthority(authority string) (string, bool) {
	s := strings.TrimSpace(authority)
	if s == "" || strings.ContainsAny(s, "/?#") {
		return "", false
	}
	// 裸 authority 不能用 url.Parse：它会解析成 scheme + opaque
	// （"h:8080" → Scheme="h"、Opaque="8080"），"127.0.0.1:8080" 更是直接报错。
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" {
		return "", false
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return net.JoinHostPort(host, port), true
}

// proxyTunnelTarget 判断重写结果是否为隧道目标，返回规范化后的 host:port。
//
// 只接受显式的 tcp://host:port：
//   - 相对路径、协议相对（//host/path）、裸 host:port 一律为 false；
//   - 带路径、查询串、片段（tcp://host:port/x、?、#）一律为 false；
//   - 缺少端口、端口非数字、端口越界（0 或 >65535）为 false。
//
// 裸 authority（host:port）只允许出现在客户端 CONNECT 的请求行里，由
// ProxyTunnelAuthority 判定——否则 RePath 里的普通字符串会被误判成外连目标。
func proxyTunnelTarget(rawurl string) (string, bool) {
	const prefix = "tcp://"
	s := strings.TrimSpace(rawurl)
	if len(s) <= len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	rest := s[len(prefix):]
	if strings.ContainsAny(rest, "/?#") {
		return "", false
	}
	// 借 url 拆分 [::1]:8080 这类 IPv6 字面量（net.SplitHostPort 对带 "tcp://"
	// 的字符串会报 "too many colons"，所以只能先去掉前缀再交给 url）。
	u, err := url.Parse(prefix + rest)
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	port := u.Port()
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return net.JoinHostPort(u.Hostname(), port), true
}

// proxyRouteTarget 把重写得到的绝对 URL 解析成可请求的 *url.URL。
//
// rawQuery 是客户端原始查询串：仅当目标自身不带查询串时才追加，
// 这样 RePath 里写死查询参数时以配置为准。
func proxyRouteTarget(rawurl, rawQuery string) (*url.URL, bool) {
	s := strings.TrimSpace(rawurl)
	if s == "" {
		return nil, false
	}

	u, err := url.Parse(s)
	if err != nil {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	if u.Host == "" {
		return nil, false
	}
	if u.Path == "" {
		u.Path = "/"
		u.RawPath = ""
	}
	// fragment 不会发给服务器，直接丢弃。
	u.Fragment = ""
	u.RawFragment = ""

	if u.RawQuery == "" && rawQuery != "" {
		u.RawQuery = rawQuery
	}
	return u, true
}
