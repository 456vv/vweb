package config

import (
	"net/http"
	"strings"
	"testing"

	"github.com/456vv/vweb/v3"
	"github.com/quic-go/quic-go/http3"
)

func protoBits(t *testing.T, rt http.RoundTripper) *http.Protocols {
	t.Helper()
	tr, ok := rt.(*http.Transport)
	if !ok {
		t.Fatalf("期望 *http.Transport，得到 %T", rt)
	}
	if tr.Protocols == nil {
		t.Fatal("http1/http2/h2c 实现应显式设置 Protocols")
	}
	return tr.Protocols
}

func TestSiteProxy_ConfigProxyTransport_Default(t *testing.T) {
	rt, err := (&SiteProxy{}).ConfigProxyTransport()
	if err != nil {
		t.Fatalf("ConfigProxyTransport: %v", err)
	}

	tr, ok := rt.(*http.Transport)
	if !ok {
		t.Fatalf("默认实现应为 *http.Transport，得到 %T", rt)
	}
	// 以 DefaultTransport 为底：环境代理可用，且 https 下自动尝试 HTTP/2
	if tr.Proxy == nil {
		t.Error("默认应带 ProxyFromEnvironment")
	}
	protos := protoBits(t, rt)
	if !protos.HTTP1() || !protos.HTTP2() {
		t.Errorf("默认应同时支持 http1/http2，得到 %s", protos)
	}
}

func TestSiteProxy_ConfigProxyTransport_Protocols(t *testing.T) {
	tests := []struct {
		name      string
		protocols []string
		wantErr   bool
		check     func(t *testing.T, rt http.RoundTripper)
	}{
		{
			name:      "仅 http1",
			protocols: []string{"http1"},
			check: func(t *testing.T, rt http.RoundTripper) {
				protos := protoBits(t, rt)
				if !protos.HTTP1() || protos.HTTP2() {
					t.Errorf("protocols = %s", protos)
				}
			},
		},
		{
			name:      "显式 http1+http2",
			protocols: []string{"http1", "http2"},
			check: func(t *testing.T, rt http.RoundTripper) {
				protos := protoBits(t, rt)
				if !protos.HTTP1() || !protos.HTTP2() {
					t.Errorf("protocols = %s", protos)
				}
			},
		},
		{
			name:      "仅 http2",
			protocols: []string{"http2"},
			check: func(t *testing.T, rt http.RoundTripper) {
				protos := protoBits(t, rt)
				if !protos.HTTP1() || !protos.HTTP2() {
					t.Errorf("protocols = %s", protos)
				}
			},
		},
		{
			name:      "h2c 明文 HTTP/2",
			protocols: []string{"h2c"},
			check: func(t *testing.T, rt http.RoundTripper) {
				protos := protoBits(t, rt)
				if !protos.UnencryptedHTTP2() || protos.HTTP1() {
					t.Errorf("h2c 需要排除 HTTP1，得到 %s", protos)
				}
			},
		},
		{
			name:      "HTTP/3",
			protocols: []string{"http3"},
			check: func(t *testing.T, rt http.RoundTripper) {
				if _, ok := rt.(*http3.Transport); !ok {
					t.Errorf("http3 应使用 quic-go 的 *http3.Transport，得到 %T", rt)
				}
			},
		},
		{
			name:      "h2c 与 http1 冲突",
			protocols: []string{"h2c", "http1"},
			wantErr:   true,
		},
		{
			name:      "未知协议",
			protocols: []string{"carrier-pigeon"},
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, err := (&SiteProxy{Protocols: tt.protocols}).ConfigProxyTransport()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("期望报错，得到 %T", rt)
				}
				if !strings.Contains(err.Error(), "Protocols") {
					t.Errorf("错误信息应指出 Protocols 问题: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("意外错误: %v", err)
			}
			tt.check(t, rt)
		})
	}
}

func TestSiteProxy_ConfigProxyTransport_Fields(t *testing.T) {
	conf := SiteProxy{
		ProxyURL:               "http://127.0.0.1:9",
		MaxIdleConns:           50,
		MaxIdleConnsPerHost:    8,
		MaxConnsPerHost:        3,
		ResponseHeaderTimeout:  1200,
		IdleConnTimeout:        4000,
		TLSHandshakeTimeout:    500,
		ExpectContinueTimeout:  200,
		DisableKeepAlives:      true,
		DisableCompression:     true,
		ForceAttemptHTTP2:      true,
		ReadBufferSize:         1024,
		WriteBufferSize:        2048,
		MaxResponseHeaderBytes: 1 << 16,
		TLS:                    &SitePluginTLS{ServerName: "api.internal", InsecureSkipVerify: true},
	}

	rt, err := conf.ConfigProxyTransport()
	if err != nil {
		t.Fatalf("ConfigProxyTransport: %v", err)
	}
	tr := rt.(*http.Transport)

	if tr.MaxIdleConns != 50 || tr.MaxIdleConnsPerHost != 8 || tr.MaxConnsPerHost != 3 {
		t.Errorf("连接数未生效: %+v", tr)
	}
	if tr.ResponseHeaderTimeout.Milliseconds() != 1200 || tr.IdleConnTimeout.Milliseconds() != 4000 {
		t.Errorf("超时未生效: %+v", tr)
	}
	if tr.TLSHandshakeTimeout.Milliseconds() != 500 || tr.ExpectContinueTimeout.Milliseconds() != 200 {
		t.Errorf("TLS/继续超时未生效: %+v", tr)
	}
	if !tr.DisableKeepAlives || !tr.DisableCompression {
		t.Error("反向开关未生效")
	}
	if !tr.ForceAttemptHTTP2 {
		t.Error("ForceAttemptHTTP2 未生效")
	}
	if tr.TLSClientConfig == nil || !tr.TLSClientConfig.InsecureSkipVerify ||
		tr.TLSClientConfig.ServerName != "api.internal" {
		t.Errorf("TLS 配置未生效: %+v", tr.TLSClientConfig)
	}
	if tr.Proxy == nil {
		t.Error("ProxyURL 未生效")
	}

	// 相同配置两次构造不得共享 TLS 配置指针
	rt2, err := conf.ConfigProxyTransport()
	if err != nil {
		t.Fatalf("二次构造失败: %v", err)
	}
	if tr.TLSClientConfig == rt2.(*http.Transport).TLSClientConfig {
		t.Error("多次构造共享了 TLS 配置指针，存在并发风险")
	}
}

func TestSiteProxy_HostModeAndFlags(t *testing.T) {
	if got := (&SiteProxy{}).HostModeValue(); got != vweb.HostModeTarget {
		t.Errorf("默认 HostMode 应为 target，得到 %v", got)
	}
	if got := (&SiteProxy{HostMode: "preserve"}).HostModeValue(); got != vweb.HostModePreserve {
		t.Errorf("preserve 解析失败，得到 %v", got)
	}
	if got := (&SiteProxy{HostMode: "target"}).HostModeValue(); got != vweb.HostModeTarget {
		t.Errorf("target 解析失败，得到 %v", got)
	}

	conf := SiteProxy{HostMode: "bogus"}
	if _, err := conf.ConfigProxyTransport(); err == nil {
		t.Error("未知 HostMode 应报错")
	}

	if !(&SiteProxy{}).ForwardedValue() {
		t.Error("Forwarded 默认应为开")
	}
	if (&SiteProxy{DisableForwarded: true}).ForwardedValue() {
		t.Error("DisableForwarded 未生效")
	}
	if !(&SiteProxy{}).ErrorPageEnabled() {
		t.Error("ErrorPage 默认应为开")
	}
	if (&SiteProxy{DisableErrorPage: true}).ErrorPageEnabled() {
		t.Error("DisableErrorPage 未生效")
	}
}

func TestSitePublic_ConfigSiteProxy(t *testing.T) {
	pub := SitePublic{Proxy: map[string]SiteProxy{
		"default": {
			Protocols:             []string{"http1"},
			ResponseHeaderTimeout: 1000,
			DisableForwarded:      true,
		},
	}}

	t.Run("合并公共配置", func(t *testing.T) {
		origin := SiteProxy{PublicName: "default", ResponseHeaderTimeout: 2000}
		if !pub.ConfigSiteProxy(&origin, nil) {
			t.Fatal("合并失败")
		}
		if len(origin.Protocols) != 1 || origin.Protocols[0] != "http1" {
			t.Errorf("公共 Protocols 未继承: %v", origin.Protocols)
		}
		if origin.ResponseHeaderTimeout != 2000 {
			t.Errorf("站点字段应覆盖公共: %d", origin.ResponseHeaderTimeout)
		}
		if origin.ForwardedValue() {
			t.Error("公共 DisableForwarded 未继承")
		}
	})

	t.Run("公共字段不被共享", func(t *testing.T) {
		origin := SiteProxy{PublicName: "default"}
		if !pub.ConfigSiteProxy(&origin, nil) {
			t.Fatal("合并失败")
		}
		origin.Protocols = append(origin.Protocols, "http2")
		if got := pub.Proxy["default"].Protocols; len(got) != 1 || got[0] != "http1" {
			t.Errorf("公共配置被修改: %v", got)
		}
	})

	t.Run("引用不存在的公共配置", func(t *testing.T) {
		origin := SiteProxy{PublicName: "missing"}
		if pub.ConfigSiteProxy(&origin, nil) {
			t.Error("未找到公共配置时应返回 false")
		}
	})

	t.Run("PublicName 为空", func(t *testing.T) {
		origin := SiteProxy{}
		if pub.ConfigSiteProxy(&origin, nil) {
			t.Error("PublicName 为空时应返回 false")
		}
	})
}
