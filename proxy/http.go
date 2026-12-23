package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// NewRequest 由入站请求与转发目标构造发往上游的请求。
//
// 返回的请求已 clone、清空 RequestURI、剥离逐跳标头，并按需补 Forwarded 头。
// 原请求不会被修改，Body 由上游传输层负责关闭。
func NewRequest(r *http.Request, target *url.URL, opt Options) (*http.Request, error) {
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
		out.Header.Set("X-Forwarded-Proto", requestScheme(r))
		if r.Host != "" {
			out.Header.Set("X-Forwarded-Host", r.Host)
		}
	}

	for name, value := range opt.ReqHeader {
		out.Header.Del(name)
		for _, v := range value {
			out.Header.Add(name, v)
		}
	}

	return out, nil
}

// 可选缓冲区池，降低高并发下的分配压力
var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32*1024)
		return &b
	},
}

// WriteResponse 把上游响应写回客户端。
//
// 会剥离逐跳标头、透传 Trailer，并流式拷贝 body（不整块缓冲）。
// 返回写错误，调用方可据此判断客户端是否提前断开。
func WriteResponse(w http.ResponseWriter, resp *http.Response) error {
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

// HostMode 决定转发时发给上游的 Host 头。
type HostMode uint8

const (
	// HostModePreserve 透传客户端原始 Host（透明网关语义）。
	HostModePreserve HostMode = iota
	// HostModeTarget 使用上游 URL 的 Host（常规反向代理语义，默认）。
	HostModeTarget
)

// Options 是单次转发时与请求相关的策略。
type Options struct {
	HostMode  HostMode // Host 头策略
	Forwarded bool     // 是否补 X-Forwarded-For/Proto/Host
	ReqHeader http.Header
}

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

// requestScheme 返回入站请求的协议。
func requestScheme(r *http.Request) string {
	if r != nil && r.TLS != nil {
		return "https"
	}
	return "http"
}
