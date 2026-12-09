package vweb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// ProxyTransport 是上游传输层。
//
// 方法集与 http.RoundTripper 完全一致，因此 *http.Transport、
// *http2.Transport、*http3.Transport 以及任何第三方包装器都直接满足。
// 实现必须满足：
//   - 并发安全：同一实例会被多个 goroutine 同时使用
//   - 不修改传入的 *http.Request（调用方已 clone，实现方也不应回写）
//   - 响应 req.Context() 的取消
//   - 不返回 (nil, nil)，不自行跟随 3xx
//   - 返回 101 时，resp.Body 是 io.ReadWriteCloser（由 Transport 保证）
type ProxyTransport interface {
	http.RoundTripper
}

// ProxyIdleCloser 是可选能力：回收空闲连接。
// 不写进 ProxyTransport，第三方的日志/重试/熔断包装器不必被迫实现。
type ProxyIdleCloser interface {
	CloseIdleConnections()
}

// ProxyCloseIdle 回收代理的空闲连接；实现不支持时静默跳过。
func ProxyCloseIdle(rt ProxyTransport) {
	if rt == nil {
		return
	}
	if c, ok := rt.(ProxyIdleCloser); ok {
		c.CloseIdleConnections()
	}
}

// ErrProxyTarget 表示转发目标不是合法的 http/https 绝对 URL。
var ErrProxyTarget = errors.New("vweb: 非法的转发目标")

// ProxyIsTarget 判断重写结果是否可以交给代理转发。
//
// 只接受 http/https 绝对 URL；协议相对（//host/path）、相对路径、
// ftp/ws 等一律为 false，避免误判成外部请求。
func ProxyIsTarget(rawurl string) bool {
	_, err := ProxyParseTarget(rawurl, "")
	return err == nil
}

// ProxyParseTarget 把重写得到的绝对 URL 解析成可请求的 *url.URL。
//
// rawQuery 是客户端原始查询串：仅当目标自身不带查询串时才追加，
// 这样 RePath 里写死查询参数时以配置为准。
func ProxyParseTarget(rawurl, rawQuery string) (*url.URL, error) {
	s := strings.TrimSpace(rawurl)
	if s == "" {
		return nil, fmt.Errorf("%w: 为空", ErrProxyTarget)
	}

	u, err := url.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProxyTarget, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("%w: 协议 %q 不受支持（仅 http/https）", ErrProxyTarget, u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("%w: 缺少主机（%q）", ErrProxyTarget, rawurl)
	}
	if u.Path == "" {
		u.Path = "/"
		u.RawPath = ""
	}
	// fragment 不会发给服务器，直接丢弃。
	u.Fragment = ""
	u.RawFragment = ""

	if rawQuery != "" {
		if u.RawQuery != "" {
			u.RawQuery += "&"
		}
		u.RawQuery += rawQuery
	}
	return u, nil
}

// HostMode 决定转发时发给上游的 Host 头。
type HostMode uint8

const (
	// HostModePreserve 透传客户端原始 Host（透明网关语义）。
	HostModePreserve HostMode = iota
	// HostModeTarget 使用上游 URL 的 Host（常规反向代理语义，默认）。
	HostModeTarget
)

// ParseHostMode 解析配置里的 HostMode，空值表示 HostModeTarget。
func ParseHostMode(s string) (HostMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "target":
		return HostModeTarget, nil
	case "preserve":
		return HostModePreserve, nil
	}
	return HostModeTarget, fmt.Errorf("vweb: 未知的 HostMode %q（可选 preserve/target）", s)
}

// ProxyOptions 是单次转发时与请求相关的策略。
type ProxyOptions struct {
	HostMode  HostMode // Host 头策略
	Forwarded bool     // 是否补 X-Forwarded-For/Proto/Host
	Proto     string   // 入站协议："http" / "https"
}

// NewProxyRequest 由入站请求与转发目标构造发往上游的请求。
//
// 返回的请求已 clone、清空 RequestURI、剥离逐跳标头，并按需补 Forwarded 头。
// 原请求不会被修改，Body 由上游传输层负责关闭。
func NewProxyRequest(r *http.Request, target *url.URL, opt ProxyOptions) (*http.Request, error) {
	if r == nil {
		return nil, errors.New("vweb: 请求为 nil")
	}
	if target == nil {
		return nil, errors.New("vweb: 转发目标为 nil")
	}

	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.URL = target

	switch opt.HostMode {
	case HostModePreserve:
		out.Host = r.Host
	default:
		out.Host = target.Host
	}
	if out.Host == "" {
		out.Host = target.Host
	}

	RemoveHopHeaders(out.Header)

	if opt.Forwarded {
		if ip := remoteIP(r.RemoteAddr); ip != "" {
			if prior := r.Header.Get("X-Forwarded-For"); prior != "" {
				out.Header.Set("X-Forwarded-For", prior+", "+ip)
			} else {
				out.Header.Set("X-Forwarded-For", ip)
			}
		}
		if opt.Proto != "" {
			out.Header.Set("X-Forwarded-Proto", opt.Proto)
		}
		if r.Host != "" {
			out.Header.Set("X-Forwarded-Host", r.Host)
		}
	}
	return out, nil
}

// remoteIP 从 RemoteAddr 里取出客户端 IP，取不到时返回空串。
func remoteIP(remoteAddr string) string {
	if remoteAddr == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

// ProxyWriteResponse 把上游响应写回客户端。
//
// 会剥离逐跳标头、透传 Trailer，并流式拷贝 body（不整块缓冲）。
// 返回写错误，调用方可据此判断客户端是否提前断开。
func ProxyWriteResponse(w http.ResponseWriter, resp *http.Response) error {
	if resp == nil {
		return errors.New("vweb: 上游响应为 nil")
	}
	if resp.StatusCode == http.StatusSwitchingProtocols {
		return errors.New("vweb: 101 响应必须走升级通道")
	}

	wh := w.Header()
	// 避免泄露服务器默认值，随后按上游标头覆盖。
	wh.Del("Content-Type")
	wh.Del("Server")

	RemoveHopHeaders(resp.Header)
	for key, values := range resp.Header {
		for _, value := range values {
			wh.Add(key, value)
		}
	}

	// 先声明 Trailer 名字，body 读完后回填。
	if len(resp.Trailer) > 0 {
		names := make([]string, 0, len(resp.Trailer))
		for k := range resp.Trailer {
			names = append(names, k)
		}
		wh.Set("Trailer", strings.Join(names, ", "))
	}

	w.WriteHeader(resp.StatusCode)

	// 204/304 不允许有 body；NoBody（或测试里的空 body）直接结束。
	if resp.Body == nil || resp.Body == http.NoBody || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotModified {
		return nil
	}
	body := resp.Body
	defer body.Close()

	flusher, canFlush := w.(http.Flusher)

	bufp := copyBufPool.Get().(*[]byte)
	p := *bufp
	defer copyBufPool.Put(bufp)

	for {
		nr, er := body.Read(p)
		if nr > 0 {
			nw, ew := w.Write(p[:nr])
			if ew != nil {
				return ew
			}
			if nr != nw {
				return io.ErrShortWrite
			}
			if canFlush {
				flusher.Flush()
			}
		}
		if er != nil {
			if er != io.EOF {
				return er
			}
			break
		}
	}

	if len(resp.Trailer) > 0 {
		for k, values := range resp.Trailer {
			for _, v := range values {
				wh.Set(http.TrailerPrefix+k, v)
			}
		}
		if canFlush {
			flusher.Flush()
		}
	}
	return nil
}

// ProxyStatus 把传输层错误映射成响应状态码。
//
// 499 表示客户端已断开，此时不应再写响应，只用于日志/指标。
func ProxyStatus(err error, ctx context.Context) int {
	if ctx != nil && ctx.Err() != nil {
		return 499
	}
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		// 请求体超过 MaxBodySize。
		return http.StatusRequestEntityTooLarge
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return http.StatusGatewayTimeout
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return http.StatusGatewayTimeout
	}
	return http.StatusBadGateway
}

// hopHeaders 是不应在代理间转发的逐跳标头（RFC 7230 §6.1）。
var hopHeaders = []string{
	"Connection", "Proxy-Connection", "Keep-Alive",
	"Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

// RemoveHopHeaders 删除逐跳标头，包括 Connection 头里列举的自定义标头。
func RemoveHopHeaders(h http.Header) {
	if h == nil {
		return
	}
	for _, c := range h.Values("Connection") {
		for _, f := range strings.Split(c, ",") {
			if f = strings.TrimSpace(f); f != "" {
				h.Del(f)
			}
		}
	}
	for _, k := range hopHeaders {
		h.Del(k)
	}
}
