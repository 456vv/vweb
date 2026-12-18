package config

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/456vv/verror"
	"github.com/quic-go/quic-go/http3"
)

// TLSClientConfig 依据配置构造独立的 *tls.Config。
//
// 返回 nil 表示未配置 TLS（使用 Go 默认值）。每次调用都会新建对象，
// 因此可以安全地交给不同的 Transport 使用。
func (T *SitePluginTLS) TLSClientConfig() (*tls.Config, error) {
	if T == nil {
		return nil, nil
	}

	tlsConfig := &tls.Config{
		ServerName:         T.ServerName,
		InsecureSkipVerify: T.InsecureSkipVerify,
	}

	// 正确复制切片：使用 append 分配独立底层数组，避免 copy 在 nil 切片上失效，以及数据竞争。
	if len(T.NextProtos) > 0 {
		tlsConfig.NextProtos = append([]string(nil), T.NextProtos...)
	}
	if len(T.CipherSuites) > 0 {
		tlsConfig.CipherSuites = append([]uint16(nil), T.CipherSuites...)
	}
	// CipherSuites 为 nil 时由 crypto/tls 使用内部默认安全套件，无需显式赋值。
	if len(T.CurvePreferences) > 0 {
		tlsConfig.CurvePreferences = append([]tls.CurveID(nil), T.CurvePreferences...)
	}

	// ClientSessionCache：仅正数时启用；0 或负数均不创建缓存。
	if T.ClientSessionCache > 0 {
		tlsConfig.ClientSessionCache = tls.NewLRUClientSessionCache(T.ClientSessionCache)
	}

	// 根证书池：优先使用系统证书，并 Clone 后再追加用户证书，避免修改全局系统池导致并发问题。
	if sysPool, err := x509.SystemCertPool(); err == nil && sysPool != nil {
		tlsConfig.RootCAs = sysPool.Clone()
	} else {
		tlsConfig.RootCAs = x509.NewCertPool()
	}

	for _, filename := range T.RootCAs {
		caData, err := os.ReadFile(filename)
		if err != nil {
			return nil, verror.TrackErrorf("%s: %s", filename, err.Error())
		}

		// 扩展名大小写不敏感，兼容 Windows / macOS / Linux 文件系统差异。
		ext := strings.ToLower(filepath.Ext(filename))
		switch ext {
		case ".cer":
			certificates, err := x509.ParseCertificates(caData)
			if err != nil {
				return nil, fmt.Errorf("%s: %s", filename, err.Error())
			}
			for _, cert := range certificates {
				tlsConfig.RootCAs.AddCert(cert)
			}
		case ".pem", ".crt":
			if !tlsConfig.RootCAs.AppendCertsFromPEM(caData) {
				return nil, fmt.Errorf("%s: not a valid PEM format", filename)
			}
		default:
			return nil, fmt.Errorf("TLS.RootCAs[\"%s\"]: unsupported file type, only \".cer/.crt/.pem\" are supported", filename)
		}
	}
	return tlsConfig, nil
}

// newHTTPTransport 构造 http1/http2/h2c 的上游传输层。
func newHTTPTransport(conf *SiteProxy, protos proxyProtocols, tlsConfig *tls.Config) (http.RoundTripper, error) {
	var tr *http.Transport
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		// Clone 自带 ProxyFromEnvironment 与 30s 拨号超时，避免"零值 Transport 无超时"。
		tr = dt.Clone()
	} else {
		tr = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}

	// ---------- 代理 ----------
	if conf.ProxyURL != "" {
		u, err := url.Parse(conf.ProxyURL)
		if err != nil {
			return nil, fmt.Errorf("代理地址无效 ConfigSiteProxy.ProxyURL(%s): %v", conf.ProxyURL, err)
		}
		tr.Proxy = http.ProxyURL(u)
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}

	// ---------- 拨号 ----------
	d, err := newProxyDialer(conf)
	if err != nil {
		return nil, err
	}

	// ---------- 连接与超时 ----------
	// 0 表示沿用 DefaultTransport 的默认值，而不是"永不超时"。
	if conf.MaxIdleConns != 0 {
		tr.MaxIdleConns = conf.MaxIdleConns
	}
	if conf.MaxIdleConnsPerHost != 0 {
		tr.MaxIdleConnsPerHost = conf.MaxIdleConnsPerHost
	}
	if conf.MaxConnsPerHost != 0 {
		tr.MaxConnsPerHost = conf.MaxConnsPerHost
	}
	if conf.MaxResponseHeaderBytes != 0 {
		tr.MaxResponseHeaderBytes = conf.MaxResponseHeaderBytes
	}
	if conf.ReadBufferSize != 0 {
		tr.ReadBufferSize = conf.ReadBufferSize
	}
	if conf.WriteBufferSize != 0 {
		tr.WriteBufferSize = conf.WriteBufferSize
	}

	tr.DisableKeepAlives = conf.DisableKeepAlives
	tr.DisableCompression = conf.DisableCompression
	tr.ForceAttemptHTTP2 = conf.ForceAttemptHTTP2

	tr.ResponseHeaderTimeout = timeoutOr(conf.ResponseHeaderTimeout, httpTransportTimeout.responseHeader)
	tr.ExpectContinueTimeout = timeoutOr(conf.ExpectContinueTimeout, httpTransportTimeout.expectContinue)
	tr.IdleConnTimeout = timeoutOr(conf.IdleConnTimeout, httpTransportTimeout.idleConn)
	tr.TLSHandshakeTimeout = timeoutOr(conf.TLSHandshakeTimeout, httpTransportTimeout.tlsHandshake)

	// ---------- TLS ----------
	tr.TLSClientConfig = tlsConfig

	// ---------- 协议 ----------
	// 显式设置 Protocols：设了 TLSClientConfig 或自定义 Dial 后，
	// http.Transport 默认会保守地关闭 HTTP/2（见 Go 源码 protocols()）。
	p := new(http.Protocols)
	if protos.h2c {
		// 明文 HTTP/2 采用先验知识，必须排除 HTTP1（Go 的硬约束）。
		p.SetUnencryptedHTTP2(true)
	} else {
		p.SetHTTP1(true)
		if protos.http2 {
			p.SetHTTP2(true)
		}
	}
	tr.Protocols = p

	// ---------- 定向拨号 ----------
	// 只有在配置了 Addr 且未配置代理时，才使用定向拨号。
	if conf.Addr != "" && conf.ProxyURL == "" {
		addr := conf.Addr
		tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, addr)
		}
		if tlsConfig != nil {
			tlsDialer := &tls.Dialer{NetDialer: d, Config: tlsConfig}
			tr.DialTLSContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return tlsDialer.DialContext(ctx, network, addr)
			}
		} else {
			tr.DialTLSContext = nil
		}
	} else {
		// 复用 Transport 时清掉旧的定向拨号，回到标准解析 + 代理逻辑。
		tr.DialContext = d.DialContext
		tr.DialTLSContext = nil
		if tlsConfig != nil {
			tlsDialer := &tls.Dialer{NetDialer: d, Config: tlsConfig}
			tr.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return tlsDialer.DialContext(ctx, network, addr)
			}
		} else {
			tr.DialTLSContext = nil
		}
	}

	return tr, nil
}

// newHTTP3Transport 构造基于 QUIC 的 HTTP/3 传输层。
func newHTTP3Transport(conf *SiteProxy, tlsConfig *tls.Config) http.RoundTripper {
	tr := &http3.Transport{
		TLSClientConfig:    tlsConfig,
		DisableCompression: conf.DisableCompression,
	}
	if conf.MaxResponseHeaderBytes > 0 {
		tr.MaxResponseHeaderBytes = int(conf.MaxResponseHeaderBytes)
	}
	return tr
}
