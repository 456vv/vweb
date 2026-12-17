package vweb

import (
	"errors"
	"net"
	"net/http"

	"github.com/456vv/vweb/v3/proxy"
)

// PluginHTTP http插件接口
type PluginHTTP interface {
	Type() PluginType                                           // 类型
	ServeHTTP(w http.ResponseWriter, r *http.Request)           // 服务HTTP
	RoundTrip(r *http.Request) (resp *http.Response, err error) // 代理
	CancelRequest(req *http.Request)                            // 取消HTTP请求
	CloseIdleConnections()                                      // 关闭空闲连接
	RegisterProtocol(scheme string, rt http.RoundTripper)       // 注册新协议
}

// PluginHTTPClient 插件HTTP客户端
type PluginHTTPClient struct {
	Tr     *http.Transport // 客户端
	Addr   string          // 地址
	Scheme string          // 协议（用于默认填充）
	Host   string          // 请求Host（用于默认填充）
	Dialer *net.Dialer
}

// Connection 快速连接HTTP
//
//	PluginHTTP	插件HTTP
//	error		错误
func (T *PluginHTTPClient) Connection() (PluginHTTP, error) {
	if T.Tr == nil {
		return nil, errors.New("vweb: Tr字段不可以为空！")
	}

	phttp := &pluginHTTP{
		tr:     T.Tr,
		host:   T.Host,
		scheme: T.Scheme,
	}
	if T.Addr != "" && T.Tr.Proxy == nil {
		phttp.rewriteHost = T.Addr
	}
	return phttp, nil
}

// pluginHTTP 连接HTTP
type pluginHTTP struct {
	tr          *http.Transport
	host        string
	scheme      string
	rewriteHost string
}

// 插件类型
//
//	PluginType 插件类型
func (T *pluginHTTP) Type() PluginType {
	return PluginTypeHTTP
}

// ServeHTTP 服务器处理
//
//	w http.ResponseWriter    响应
//	r *http.Request          请求
func (T *pluginHTTP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	resp, err := T.RoundTrip(r)
	if err != nil {
		// 504 网关超时：作为代理，未及时从上游收到请求
		http.Error(w, err.Error(), http.StatusGatewayTimeout)
		return
	}
	// 剥离逐跳标头、补 Trailer 声明并流式写回（与 serveHTTP 的转发共用实现）。
	if err := proxy.WriteResponse(w, resp); err != nil {
		// 写失败通常是客户端已断开或上游截断，保持沉默避免刷屏。
		_ = err
	}
}

// RoundTrip 单一的HTTP请求
//
//	r *http.Request            请求
//	resp *http.Response        响应
//	err error                  错误
func (T *pluginHTTP) RoundTrip(r *http.Request) (resp *http.Response, err error) {
	outreq := r.Clone(r.Context())
	// 服务端请求的 RequestURI 对客户端请求无意义；清掉以免日后换成 http.Client 时踩坑。
	outreq.RequestURI = ""
	proxy.RemoveHopHeaders(outreq.Header)
	// 由于req中的URL不完整，需要补充
	T.fillCompleteURL(outreq)
	return T.tr.RoundTrip(outreq)
}

// fillCompleteURL 补充完整URL
//
//	r *http.Request          请求
func (T *pluginHTTP) fillCompleteURL(r *http.Request) {
	if r.Host == "" {
		r.Host = T.host
		r.Header.Set("Host", r.Host)
	}
	if T.rewriteHost != "" {
		r.URL.Host = T.rewriteHost
	} else if r.URL.Host == "" {
		r.URL.Host = r.Host
	}
	if r.URL.Scheme == "" {
		if T.scheme != "" {
			r.URL.Scheme = T.scheme
		} else if r.TLS != nil {
			r.URL.Scheme = "https"
		} else {
			r.URL.Scheme = "http"
		}
	}
}

// CancelRequest 取消HTTP请求
//
//	r *http.Request            请求
func (T *pluginHTTP) CancelRequest(r *http.Request) {
	T.tr.CancelRequest(r)
}

// CloseIdleConnections 关闭空闲连接
func (T *pluginHTTP) CloseIdleConnections() {
	T.tr.CloseIdleConnections()
}

// RegisterProtocol 注册新协议
//
//	scheme string					协议
//	rt http.RoundTripper            新代理
func (T *pluginHTTP) RegisterProtocol(scheme string, rt http.RoundTripper) {
	T.tr.RegisterProtocol(scheme, rt)
}
