package config

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/456vv/vconnpool/v3"
	"github.com/456vv/vweb/v3"
	"github.com/456vv/vweb/v3/builtin"
	"github.com/456vv/vweb/v3/proxy"
	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
)

// HandleFunc 类型定义。
type HandleFunc func(name string, dsc, src reflect.Value) bool

// configExclude 返回一个过滤函数：跳过零值源字段，或由自定义 handle 决定跳过。
// 兼容指针、切片、map、接口、数组、chan、func 等反射类型的零值判断。
// 返回 true 表示跳过该字段（不从 src 写入 dst）。
func configExclude(handle HandleFunc) HandleFunc {
	return func(name string, dsc, src reflect.Value) bool {
		if handle != nil && handle(name, dsc, src) {
			return true
		}
		if !src.IsValid() {
			return true
		}
		// 更完整的零值判断，覆盖常见可配置类型
		switch t := src.Kind(); t {
		case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
			if (t == reflect.Slice || t == reflect.Map) && src.Len() == 0 {
				return true
			}
			return src.IsNil()
		case reflect.Array:
			// 数组全零才视为零
			for i := 0; i < src.Len(); i++ {
				if !src.Index(i).IsZero() {
					return false
				}
			}
			return true
		default:
			return src.IsZero()
		}
	}
}

func publicCopy(transit, dsc, src any, handle HandleFunc) bool {
	if builtin.CopyStructDeep(transit, dsc, nil) != nil {
		return false
	}

	if builtin.CopyStructDeep(transit, src, configExclude(handle)) != nil {
		return false
	}
	return true
}

// SiteForward 配置-转发-配置
type SiteForward struct {
	Status       bool     `yaml:"Status"`       // 启用或禁止
	Path         []string `yaml:"Path"`         // 多种路径匹配
	ExcludePath  []string `yaml:"ExcludePath"`  // 排除多种路径匹配
	RePath       string   `yaml:"RePath"`       // 重写路径
	RedirectCode int      `yaml:"RedirectCode"` // 重定向状态码，默认不转向
	End          bool     `yaml:"End"`          // 不进行二次匹配/转发
	Proxy        string   `yaml:"Proxy"`        // 引用站点 Proxy 集合中的名字，空=default
}

// SiteForwards 转发集合
type SiteForwards struct {
	// 引用公共配置后，该结构中的字段如果也有设置，将会优先使用。
	PublicName string        `yaml:"PublicName"` // 引用公共配置的名字
	List       []SiteForward `yaml:"List"`
}

// SitePluginTLS 配置-插件-TLS
type SitePluginTLS struct {
	ServerName         string        `yaml:"ServerName"`         // 服务器名称
	InsecureSkipVerify bool          `yaml:"InsecureSkipVerify"` // 跳过证书验证
	NextProtos         []string      `yaml:"NextProtos"`         // ALPN 协议，如：http/1.1
	CipherSuites       []uint16      `yaml:"CipherSuites"`       // 密码套件列表
	ClientSessionCache int           `yaml:"ClientSessionCache"` // TLS 会话恢复 ClientSessionState 缓存大小（Client 端）
	CurvePreferences   []tls.CurveID `yaml:"CurvePreferences"`   // ECDHE 握手曲线偏好（Client 端）
	RootCAs            []string      `yaml:"RootCAs"`            // 根证书文件路径列表
}

// SitePlugin 配置-插件
type SitePlugin struct {
	// 引用公共配置后，该结构中的字段如果也有设置，将会优先使用。
	PublicName string `yaml:"PublicName"` // 引用公共配置的名字
	Status     bool   `yaml:"Status"`     // 状态，是否启用

	// 公共
	Addr          string `yaml:"Addr"`          // 地址
	LocalAddr     string `yaml:"LocalAddr"`     // 本地拨号 IP
	Timeout       int64  `yaml:"Timeout"`       // 拨号超时（毫秒单位）
	KeepAlive     int64  `yaml:"KeepAlive"`     // 指定活动网络连接的保持活动探测之间的间隔（毫秒单位）
	FallbackDelay int64  `yaml:"FallbackDelay"` // 后退延时，等待双协议栈延时，（毫秒单位，默认 300ms）
	IdeConn       int    `yaml:"IdeConn"`       // 空闲连接数（历史字段名，保持导出兼容）

	// RPC
	Path    string `yaml:"Path"`    // 路径
	MaxConn int    `yaml:"MaxConn"` // 最大连接数

	// HTTP
	ProxyURL               string         `yaml:"ProxyURL"`               // 代理 URL（可含用户密码或 socks5）
	Host                   string         `yaml:"Host"`                   // Host
	Scheme                 string         `yaml:"Scheme"`                 // 协议
	TLS                    *SitePluginTLS `yaml:"TLS"`                    // TLS
	TLSHandshakeTimeout    int64          `yaml:"TLSHandshakeTimeout"`    // 握手超时（毫秒单位）
	DisableKeepAlives      bool           `yaml:"DisableKeepAlives"`      // 禁止长连接
	DisableCompression     bool           `yaml:"DisableCompression"`     // 禁止压缩
	MaxIdleConnsPerHost    int            `yaml:"MaxIdleConnsPerHost"`    // 每个主机最大空闲连接
	MaxConnsPerHost        int            `yaml:"MaxConnsPerHost"`        // 每个主机最大连接
	IdleConnTimeout        int64          `yaml:"IdleConnTimeout"`        // 空闲连接超时（毫秒单位）
	ResponseHeaderTimeout  int64          `yaml:"ResponseHeaderTimeout"`  // 请求 Header 超时（毫秒单位）
	ExpectContinueTimeout  int64          `yaml:"ExpectContinueTimeout"`  // 发送 Expect: 100-continue 的 PUT 超时
	ProxyConnectHeader     http.Header    `yaml:"ProxyConnectHeader"`     // CONNECT 代理请求额外标头
	MaxResponseHeaderBytes int64          `yaml:"MaxResponseHeaderBytes"` // 最大响应标头限制（字节）
	ReadBufferSize         int            `yaml:"ReadBufferSize"`         // 读取缓冲大小
	WriteBufferSize        int            `yaml:"WriteBufferSize"`        // 写入缓冲大小
	ForceAttemptHTTP2      bool           `yaml:"ForceAttemptHTTP2"`      // 支持 HTTP/2
}

// clone 对 SitePlugin 进行深度复制，以防并发协程共享指针/切片导致的数据竞争或非预期修改。
func (T *SitePlugin) clone() *SitePlugin {
	if T == nil {
		return nil
	}
	cp := *T
	if T.TLS != nil {
		cp.TLS = T.TLS.clone()
	}
	if T.ProxyConnectHeader != nil {
		cp.ProxyConnectHeader = T.ProxyConnectHeader.Clone()
	}
	return &cp
}

func (T *SitePlugin) ConfigPluginHTTPClient(c *vweb.PluginHTTPClient) error {
	return configHTTPClient(c, T)
}

func (T *SitePlugin) ConfigPluginRPCClient(c *vweb.PluginRPCClient) error {
	return configRPCClient(c, T)
}

// SiteProxy 一个上游代理客户端配置。
//
// 一个 SiteProxy 对应一个可复用的传输层实例（连接池），可被同站点的多条
// Forward 规则通过名字引用；未指定名字时使用站点里的 "default"。
// 字段语义与 SitePlugin 的 HTTP 段保持一致，便于运维理解。
type SiteProxy struct {
	// 引用 Sites.Public.Proxy 模板；引用后本结构中的非零字段仍然优先。
	PublicName string `yaml:"PublicName"`

	// ---------- 上游形态 ----------
	Addr string `yaml:"Addr"` // 地址
	// Host 非空表示"固定上游"：无论 RePath 写出什么主机，都连到 Host。
	// 为空时以 RePath 重写出的绝对 URL 为准（常规用法）。
	Host string `yaml:"Host"`
	// Scheme 仅在 Addr 非空时用于补全协议，默认 http。
	Scheme string `yaml:"Scheme"`
	// Protocols 上游协议集合：空 = http1+http2；可选 http1、http2、h2c、http3。
	// h2c 为明文 HTTP/2（先验知识，无降级）；http3 需要 https 上游。
	Protocols []string `yaml:"Protocols"`

	// ---------- 传输层 ----------
	ProxyURL               string         `yaml:"ProxyURL"`               // 代理 URL（可含用户密码或 socks5），空=环境代理
	LocalAddr              string         `yaml:"LocalAddr"`              // 本地拨号 IP
	DialTimeout            int64          `yaml:"DialTimeout"`            // 拨号超时（毫秒）
	DataTimeout            int64          `yaml:"DataTimeout"`            // 数据读写超时（毫秒）
	HalfCloseTimeout       int64          `yaml:"HalfCloseTimeout"`       // 半关闭后的静默收尾窗口（毫秒），0=30s，负数=沿用 DataTimeout（DataTimeout 不限时仍取 30s）
	KeepAlive              int64          `yaml:"KeepAlive"`              // 连接保活间隔（毫秒）
	FallbackDelay          int64          `yaml:"FallbackDelay"`          // 双栈回退延时（毫秒）
	TLS                    *SitePluginTLS `yaml:"TLS"`                    // 上游 TLS
	TLSHandshakeTimeout    int64          `yaml:"TLSHandshakeTimeout"`    // 握手超时（毫秒）
	DisableKeepAlives      bool           `yaml:"DisableKeepAlives"`      // 禁止长连接
	DisableCompression     bool           `yaml:"DisableCompression"`     // 禁止压缩
	MaxIdleConns           int            `yaml:"MaxIdleConns"`           // 全局最大空闲连接
	MaxIdleConnsPerHost    int            `yaml:"MaxIdleConnsPerHost"`    // 每个主机最大空闲连接
	MaxConnsPerHost        int            `yaml:"MaxConnsPerHost"`        // 每个主机最大连接
	IdleConnTimeout        int64          `yaml:"IdleConnTimeout"`        // 空闲连接超时（毫秒）
	ResponseHeaderTimeout  int64          `yaml:"ResponseHeaderTimeout"`  // 响应头超时（毫秒）
	ExpectContinueTimeout  int64          `yaml:"ExpectContinueTimeout"`  // 100-continue 超时（毫秒）
	MaxResponseHeaderBytes int64          `yaml:"MaxResponseHeaderBytes"` // 响应标头大小限制（字节）
	ReadBufferSize         int            `yaml:"ReadBufferSize"`         // 读缓冲大小
	WriteBufferSize        int            `yaml:"WriteBufferSize"`        // 写缓冲大小
	ForceAttemptHTTP2      bool           `yaml:"ForceAttemptHTTP2"`      // 自定义 TLS/Dial 时仍尝试 HTTP/2

	// ---------- 转发策略 （tcp:// && CONNECT && http(s)://)----------
	HostMode           string      `yaml:"HostMode"`           // preserve|target，默认 target
	XForwardedEnable   bool        `yaml:"XForwardedEnable"`   // 开启 X-Forwarded-* 补全
	ErrorPageEnabled   bool        `yaml:"ErrorPageEnabled"`   // 失败时默认不使用站点错误页
	MaxBodySize        int64       `yaml:"MaxBodySize"`        // 请求体上限（字节），0=不限
	ProxyConnectHeader http.Header `yaml:"ProxyConnectHeader"` // 隧道经 HTTP 代理时 CONNECT 的附加标头
}

// clone 深拷贝，避免多个站点共享 Protocols/TLS 等引用类型。
func (T *SiteProxy) clone() *SiteProxy {
	if T == nil {
		return nil
	}
	cp := *T
	if len(T.Protocols) > 0 {
		cp.Protocols = append([]string(nil), T.Protocols...)
	}
	if T.TLS != nil {
		cp.TLS = T.TLS.clone()
	}
	if T.ProxyConnectHeader != nil {
		cp.ProxyConnectHeader = T.ProxyConnectHeader.Clone()
	}
	return &cp
}

// HostModeValue 返回解析后的 HostMode；非法值回落到 target（构造期会另行报错）。
func (T *SiteProxy) HostModeValue() proxy.HostMode {
	if T == nil {
		return proxy.HostModeTarget
	}
	m, err := proxy.ParseHostMode(T.HostMode)
	if err != nil {
		return proxy.HostModeTarget
	}
	return m
}

// ForwardedValue 是否补 X-Forwarded-*，默认关闭。
func (T *SiteProxy) ForwardedValue() bool {
	return T != nil && T.XForwardedEnable
}

// DataTimeoutValue 读写空闲超时：0 取 5m，负数表示不限。
func (T *SiteProxy) DataTimeoutValue() time.Duration {
	if T != nil {
		if T.DataTimeout < 0 {
			return 0
		}
		if T.DataTimeout > 0 {
			return millis(T.DataTimeout)
		}
	}
	return 5 * time.Minute
}

// HalfCloseTimeoutValue 半关闭之后的静默收尾窗口。
func (T *SiteProxy) HalfCloseTimeoutValue() time.Duration {
	idle := T.DataTimeoutValue()
	if T == nil {
		return idle
	}
	if int64(idle) < T.HalfCloseTimeout && T.HalfCloseTimeout > 0 {
		idle = millis(T.HalfCloseTimeout)
	}
	if idle <= 0 {
		idle = 30 * time.Second
	}
	return idle
}

// DialTimeoutValue 拨号超时，0 时取 10s。
func (T *SiteProxy) DialTimeoutValue() time.Duration {
	if T != nil {
		if T.DialTimeout < 0 {
			return 0
		}
		if T.DialTimeout > 0 {
			return millis(T.DialTimeout)
		}
	}
	return 10 * time.Second
}

func (T *SiteProxy) KeepAliveValue() time.Duration {
	if T != nil {
		if T.KeepAlive < 0 {
			return 0
		}
		if T.KeepAlive > 0 {
			return millis(T.KeepAlive)
		}
	}
	return 30 * time.Second
}

func (T *SiteProxy) FallbackDelayValue() time.Duration {
	if T != nil && T.FallbackDelay > 0 {
		return millis(T.FallbackDelay)
	}
	return 0
}

// proxyProtocols 是解析后的协议集合。
type proxyProtocols struct {
	http1 bool
	http2 bool
	h2c   bool
	h3    bool
}

func (T *SiteProxy) protocolSet() (proxyProtocols, error) {
	var p proxyProtocols
	if T == nil || len(T.Protocols) == 0 {
		p.http1, p.http2 = true, true
		return p, nil
	}
	for _, raw := range T.Protocols {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "":
			continue
		case "http1", "http/1", "http/1.1", "h1":
			p.http1 = true
		case "http2", "http/2", "h2":
			p.http2 = true
		case "h2c":
			p.h2c = true
		case "http3", "http/3", "h3":
			p.h3 = true
		default:
			return p, fmt.Errorf("ConfigSiteProxy.Protocols: 未知协议 %q（可选 http1/http2/h2c/http3）", raw)
		}
	}
	if p.h2c && (p.http1 || p.http2 || p.h3) {
		return p, fmt.Errorf("ConfigSiteProxy.Protocols: h2c 不能与 http1/http2/http3 组合（明文 HTTP/2 无降级能力，需要单独一个代理）")
	}
	if p.h3 && (p.http1 || p.http2 || p.h2c) {
		return p, fmt.Errorf("ConfigSiteProxy.Protocols: http3 不能与其它协议组合（QUIC 与 TCP 传输层互斥）")
	}
	if !p.http1 && !p.http2 && !p.h2c && !p.h3 {
		return p, fmt.Errorf("ConfigSiteProxy.Protocols: 未指定有效协议")
	}
	return p, nil
}

// ConfigProxyTransport 按配置构造上游传输层。
//
// 返回值可直接用于 vweb.ProxyTransport；同一份配置多次调用会得到互不共享
// TLS 配置与缓冲区的独立实例，可安全替换旧实例。
func (T *SiteProxy) ConfigProxyTransport() (http.RoundTripper, error) {
	protos, err := T.protocolSet()
	if err != nil {
		return nil, err
	}

	tlsConfig, err := T.TLS.TLSClientConfig()
	if err != nil {
		return nil, err
	}

	if protos.h3 {
		// QUIC 要求 TLS，http:// 上游会在 RoundTrip 时报错，属预期行为。
		return newHTTP3Transport(T, tlsConfig), nil
	}

	return newHTTPTransport(T, protos, tlsConfig)
}

// newProxyDialer 按配置构造拨号器；未配置拨号相关字段时返回 nil，沿用 DefaultTransport。
func newProxyDialer(conf *SiteProxy) (*net.Dialer, error) {
	d := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if conf.DialTimeout > 0 {
		d.Timeout = millis(conf.DialTimeout)
	}
	if conf.KeepAlive > 0 {
		d.KeepAlive = millis(conf.KeepAlive)
	}
	if conf.FallbackDelay > 0 {
		d.FallbackDelay = millis(conf.FallbackDelay)
	}
	if conf.LocalAddr != "" {
		addr := conf.LocalAddr
		if _, _, err := net.SplitHostPort(addr); err != nil {
			addr = net.JoinHostPort(addr, "0")
		}
		tcpAddr, err := net.ResolveTCPAddr("tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("ConfigSiteProxy.LocalAddr 地址无法解析(%s): %w", conf.LocalAddr, err)
		}
		d.LocalAddr = tcpAddr
	}
	return d, nil
}

// SitePlugins 配置-插件
type SitePlugins struct {
	RPC  map[string]SitePlugin `yaml:"RPC"`
	HTTP map[string]SitePlugin `yaml:"HTTP"`
}

// clone 对 SitePluginTLS 进行深度复制。
func (T *SitePluginTLS) clone() *SitePluginTLS {
	if T == nil {
		return nil
	}
	cp := *T
	if len(T.NextProtos) > 0 {
		cp.NextProtos = make([]string, len(T.NextProtos))
		copy(cp.NextProtos, T.NextProtos)
	}
	if len(T.CipherSuites) > 0 {
		cp.CipherSuites = make([]uint16, len(T.CipherSuites))
		copy(cp.CipherSuites, T.CipherSuites)
	}
	if len(T.CurvePreferences) > 0 {
		cp.CurvePreferences = make([]tls.CurveID, len(T.CurvePreferences))
		copy(cp.CurvePreferences, T.CurvePreferences)
	}
	if len(T.RootCAs) > 0 {
		cp.RootCAs = make([]string, len(T.RootCAs))
		copy(cp.RootCAs, T.RootCAs)
	}
	return &cp
}

// ConfigSitePluginHTTP 从公共 HTTP 配置模板中合并配置到 origin 中
func (T *SitePlugins) ConfigSitePluginHTTP(origin *SitePlugin, handle HandleFunc) bool {
	if T == nil || origin == nil {
		return false
	}
	// HTTP map 未初始化时直接下标会 panic。
	if T.HTTP == nil {
		return false
	}
	c, ok := T.HTTP[origin.PublicName]
	if !ok {
		return false
	}

	// 深度复制副本，隔离原公共模板中 TLS、ProxyConnectHeader 等指针，规避并发数据竞争
	cCloned := c.clone()
	if builtin.CopyStructDeep(cCloned, origin, configExclude(handle)) == nil {
		*origin = *cCloned
		return true
	}
	return false
}

// ConfigSitePluginRPC 从公共 RPC 配置模板中合并配置到 origin 中
func (T *SitePlugins) ConfigSitePluginRPC(origin *SitePlugin, handle HandleFunc) bool {
	if T == nil || origin == nil {
		return false
	}
	// RPC map 未初始化时直接下标会 panic。
	if T.RPC == nil {
		return false
	}
	c, ok := T.RPC[origin.PublicName]
	if !ok {
		return false
	}

	// 深度复制副本，隔离原公共模板中 TLS 等指针，规避并发数据竞争
	cCloned := c.clone()
	if builtin.CopyStructDeep(cCloned, origin, configExclude(handle)) == nil {
		*origin = *cCloned
		return true
	}
	return false
}

// SiteHeaderType 配置-标头-类型
type SiteHeaderType struct {
	Header      map[string][]string `yaml:"Header"`      // Header
	PageExpired int64               `yaml:"PageExpired"` // 页面过期(秒单位)
}

// SiteHeader 配置-标头
type SiteHeader struct {
	// 引用公共配置后，该结构中的字段如果也有设置，将会优先使用。
	PublicName string                    `yaml:"PublicName"` // 引用公共配置的名字
	Static     map[string]SiteHeaderType `yaml:"Static"`     // 静态 Header，key 形如 ".html"
	Dynamic    map[string]SiteHeaderType `yaml:"Dynamic"`    // 动态 Header，key 形如 ".html"
	MIME       map[string]string         `yaml:"MIME"`       // MIME 类型
}

// SiteDirectory 配置-目录
type SiteDirectory struct {
	Root    string   `yaml:"Root"`    // 主目录
	Virtual []string `yaml:"Virtual"` // 虚目录
}

// RootDir 根目录
//
//	r *http.Request	    		请求
//	string			    		根目录路径
func (T *SiteDirectory) RootDir(upath string) string {
	var (
		p         = filepath.Clean(upath) // r.URL.Path
		root      = filepath.FromSlash(T.Root)
		separator = string(filepath.Separator)
	)
	if root == "" {
		root = "."
	}
	for _, v := range T.Virtual {
		if v == "" {
			continue
		}
		v = filepath.FromSlash(v)
		// 若 v 以分隔符结尾（如 "/virtual/"），pos 会指向末尾、
		// v[pos+1:] 为空串，strings.HasPrefix(p+sep, sep+"") 恒为 true，
		// 导致任意请求路径都被误判命中该虚目录。
		// 先去掉尾部多余分隔符再参与匹配。
		v = strings.TrimRight(v, separator)
		if v == "" {
			continue
		}
		pos := strings.LastIndex(v, separator)
		if pos >= 0 && strings.HasPrefix(p+separator, separator+v[pos+1:]+separator) {
			if pos == 0 {
				//	continue
				pos++
			}
			root = v[:pos]
			// Windows 下 "D:\static" 取到的 "D:" 是盘符相对路径，补成 "D:\"。
			if vol := filepath.VolumeName(v); vol != "" && root == vol {
				root = vol + separator
			}
			break
		}
	}
	return root
}

// SiteLogLevel 配置-日志-级别
type SiteLogLevel int

const (
	SiteLogLevelDisable SiteLogLevel = iota // 禁用日志记录，默认不开启
)

// SiteLog 配置-日志，这个功能后面待加。
type SiteLog struct {
	Level     SiteLogLevel `yaml:"Level"`     // 级别
	Directory string       `yaml:"Directory"` // 目录
}

// SiteSession 配置-会话
type SiteSession struct {
	// 引用公共配置后，该结构中的字段如果也有设置，将会优先使用。
	PublicName string `yaml:"PublicName"` // 引用公共配置的名字
	Name       string `yaml:"Name"`       // 会话名称
	Expired    int64  `yaml:"Expired"`    // 过期时间（秒单位，默认 20 分钟）
	Size       int    `yaml:"Size"`       // 会话 ID 长度（默认 64）
	Salt       string `yaml:"Salt"`       // 加盐（伪随机数补充熵，可为空）
}

// SiteDynamic 动态相关配置
type SiteDynamic struct {
	// 引用公共配置后，该结构中的字段如果也有设置，将会优先使用。
	PublicName string `yaml:"PublicName"` // 引用公共配置的名字

	Ext                []string `yaml:"Ext"`                // 动态文件后缀
	Cache              bool     `yaml:"Cache"`              // 动态文件缓存解析，非缓存执行
	CacheParseTimeout  int64    `yaml:"CacheParseTimeout"`  // 动态文件缓存解析超时，（秒为单位）
	CacheStaticFileDir string   `yaml:"CacheStaticFileDir"` // 缓存静态文件目录，仅适于 markdown 转 HTML
	CacheStaticTimeout int64    `yaml:"CacheStaticTimeout"` // 缓存静态超时，（秒为单位）
}

// Site 配置-站点
type Site struct {
	Status   bool   `yaml:"Status"`   // 状态，是否启动此站点
	Name     string `yaml:"Name"`     // 站点别名
	Identity string `yaml:"Identity"` // 站点维一码，可以说是池名

	Host      []string                `yaml:"Host"`      // 域名绑定
	Forward   map[string]SiteForwards `yaml:"Forward"`   // 转发
	Proxy     map[string]SiteProxy    `yaml:"Proxy"`     // 上游代理（可被 Forward 规则按名字引用）
	Plugin    SitePlugins             `yaml:"Plugin"`    // 插件
	Directory SiteDirectory           `yaml:"Directory"` // 目录

	IndexFile []string    `yaml:"IndexFile"` // 默认页
	Dynamic   SiteDynamic `yaml:"Dynamic"`

	Header    SiteHeader        `yaml:"Header"`    // HTTP头
	Log       SiteLog           `yaml:"Log"`       // 日志
	ErrorPage map[string]string `yaml:"ErrorPage"` // 错误页

	Session SiteSession `yaml:"Session"` // 会话
}

// SiteConnect 是 CONNECT 隧道网关配置（组级，来自 Sites.Public.Connect）。
//
// 客户端发来 "CONNECT host:port HTTP/1.1" 时，请求行里的 Host 是隧道目标，
// 不是本站 vhost，所以无法按站点选路：本配置挂在公共层，统一控制是否接受，
// 并用白名单限定可达目标（空白名单 = 全部拒绝，避免变成开放代理）。
//
// 隧道使用公共 Proxy 中 Connect.Proxy 指定名的条目拨号；该名字未在 Sites.Public.Proxy
// 显式配置时加载期拒绝配置，运行期严格查找失败返回 502（不回落到默认出口）。
//
// 规则语法在配置加载/更新时校验（Validate）：任何非法规则都会导致整份配置被拒绝，
// 不会在运行时静默失效（Deny 的 typo 会 fail-open，Allow 的 typo 会意外全拒）。
type SiteConnect struct {
	Status bool     `yaml:"Status"` // 是否接受客户端 CONNECT（默认关闭）
	Proxy  string   `yaml:"Proxy"`  // 使用哪个公共 Proxy 条目，空=default（default 必须在 Sites.Public.Proxy 显式配置）
	Allow  []string `yaml:"Allow"`  // 目标白名单：* 或 *.*（任意主机）、*:port（任意主机指定端口）、host、host:port、*.example.com、CIDR、IP；空=全部拒绝
	Deny   []string `yaml:"Deny"`   // 目标黑名单，优先于 Allow

	// 以下三项是“客户端准入”，与上面的 Allow/Deny（隧道目标）是两条独立的链：
	// 客户端规则决定“谁能来连”，目标规则决定“可以去哪里”，两者都通过才建隧道。
	ClientAllow    []string `yaml:"ClientAllow"`    // 客户端 IP 白名单：*、CIDR、掩码、通配符、区间、IP；空=不限制
	ClientDeny     []string `yaml:"ClientDeny"`     // 客户端 IP 黑名单，优先于 ClientAllow；空=不拒绝
	ClientIPHeader []string `yaml:"ClientIPHeader"` // 可选：从这些请求头（如 CF-Connecting-IP、X-Real-IP）取真实客户端 IP，仅在前面有可信代理时配置
}

// AllowTarget 判断 host:port 是否允许建立隧道；未启用时一律拒绝。
func (T *SiteConnect) AllowTarget(hostport string) bool {
	if T == nil || !T.Status {
		return false
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || host == "" {
		return false
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	full := net.JoinHostPort(host, port)

	for _, rule := range T.Deny {
		if connectRuleMatch(rule, host, port, full) {
			return false
		}
	}
	if len(T.Allow) == 0 {
		return false // 空白名单 = 全部拒绝
	}
	for _, rule := range T.Allow {
		if connectRuleMatch(rule, host, port, full) {
			return true
		}
	}
	return false
}

// connectRuleMatch 匹配单条 CONNECT 白/黑名单规则。
//
// 支持：* / *.*（任意主机）、*:port（任意主机指定端口）、CIDR（10.0.0.0/8）、
// 通配子域（*.example.com）、host:port、裸 IP（含 IPv6）、裸主机名。
func connectRuleMatch(rule, host, port, full string) bool {
	rule = strings.ToLower(strings.TrimSpace(rule))
	switch {
	case rule == "":
		return false
	case rule == "*" || rule == "*.*": // 任意主机、任意端口
		return true
	case strings.Contains(rule, "/"): // CIDR
		_, ipnet, err := net.ParseCIDR(rule)
		if err != nil {
			return false
		}
		ip := net.ParseIP(host)
		return ip != nil && ipnet.Contains(ip)
	case strings.HasPrefix(rule, "*."): // 通配子域，不含裸域名本身
		suffix := rule[1:] // ".example.com"
		return len(host) > len(suffix) && strings.HasSuffix(host, suffix)
	case strings.Contains(rule, ":"): // host:port 或 IPv6 字面量
		if strings.EqualFold(full, rule) {
			return true
		}
		if h, p, err := net.SplitHostPort(rule); err == nil {
			if h == "*" { // *:port：任意主机、指定端口
				return p == port
			}
			return strings.EqualFold(h, host) && p == port
		}
		if ip := net.ParseIP(strings.Trim(rule, "[]")); ip != nil {
			return ip.Equal(net.ParseIP(host))
		}
		return false
	default:
		if ip := net.ParseIP(rule); ip != nil {
			return ip.Equal(net.ParseIP(host))
		}
		return strings.EqualFold(rule, host)
	}
}

// Validate 校验 Allow/Deny 中每条规则的语法，返回第一条非法规则及原因。
// 应在配置加载/更新时调用：非法规则导致配置被拒绝，而不是在运行时静默失效
// （尤其 Deny 的 typo 会造成 fail-open，Allow 的 typo 会造成意外全拒）。
func (T *SiteConnect) Validate() error {
	if T == nil {
		return nil
	}
	for _, list := range [2][]string{T.Allow, T.Deny} {
		for _, rule := range list {
			if err := validConnectRule(rule); err != nil {
				return fmt.Errorf("SiteConnect 规则 %q 非法: %w", rule, err)
			}
		}
	}
	for _, list := range [2][]string{T.ClientAllow, T.ClientDeny} {
		for _, rule := range list {
			if err := validClientRule(rule); err != nil {
				return fmt.Errorf("SiteConnect 客户端规则 %q 非法: %w", rule, err)
			}
		}
	}
	for _, name := range T.ClientIPHeader {
		if strings.TrimSpace(name) == "" {
			return errors.New("SiteConnect.ClientIPHeader 含空请求头名")
		}
	}
	return nil
}

// validConnectRule 校验单条 CONNECT 规则的语法。
//
// 合法形式：* / *.*（任意主机）、*:port（任意主机指定端口）、*.example.com（通配子域）、
// CIDR、host:port、裸 IP（含 IPv6）、裸主机名。
func validConnectRule(rule string) error {
	rule = strings.ToLower(strings.TrimSpace(rule))
	switch {
	case rule == "":
		return errors.New("规则不能为空")
	case rule == "*" || rule == "*.*":
		return nil
	case strings.Contains(rule, "/"): // CIDR
		if _, _, err := net.ParseCIDR(rule); err != nil {
			return fmt.Errorf("CIDR 无效: %v", err)
		}
	case strings.HasPrefix(rule, "*."): // 通配子域
		if suffix := strings.TrimPrefix(rule[1:], "."); !validHostname(suffix) {
			return fmt.Errorf("通配子域后缀无效: %q", rule[1:])
		}
	case strings.Contains(rule, ":"): // host:port 或 IPv6 字面量
		if ip := net.ParseIP(strings.Trim(rule, "[]")); ip != nil {
			return nil // IPv6 字面量
		}
		h, p, err := net.SplitHostPort(rule)
		if err != nil {
			return fmt.Errorf("host:port 无效: %v", err)
		}
		if h != "*" && net.ParseIP(h) == nil && !validHostname(h) {
			return fmt.Errorf("host 无效: %q", h)
		}
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("端口无效: %q", p)
		}
	default: // 裸 IP 或裸主机名
		if net.ParseIP(rule) != nil {
			return nil
		}
		if !validHostname(rule) {
			return fmt.Errorf("host 无效: %q", rule)
		}
	}
	return nil
}

// validHostname 校验主机名/域名字符串（调用前已小写）：点分标签，仅含字母数字与
// 连字符，标签不以连字符开头或结尾。
func validHostname(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// 客户端 IP 准入（谁能来连）
//
// 与 Allow/Deny（隧道目标）是两条独立的链：
//   - Allow/Deny：决定“可以去哪里”，空白名单 = 全部拒绝（避免变成开放代理）；
//   - ClientAllow/ClientDeny：决定“谁能来连”，空白名单 = 不限制（保持历史行为）。
// 两条链都放行才建立隧道；同一条目内 ClientDeny 优先于 ClientAllow。
// ---------------------------------------------------------------------------

// ClientIP 取请求的客户端 IP（纯 IP 文本：无端口、无方括号、无 IPv6 zone）。
//
// 默认只信任 r.RemoteAddr。配置了 ClientIPHeader（如 "CF-Connecting-IP"、
// "X-Real-IP"、"X-Forwarded-For"）时按顺序逐个请求头取值，多段列表取最靠后
// 的一段（离本服务最近的那一跳）。
//
// 安全提示：请求头由客户端可写，只有在本服务前面确实存在会覆盖该头的可信代理时
// 才配置，否则客户端能伪造它绕过 ClientDeny/ClientAllow。取不到时返回空串。
func (T *SiteConnect) ClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if T != nil {
		for _, name := range T.ClientIPHeader {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if ip := lastHeaderIP(r.Header.Get(name)); ip != nil {
				return ip.String()
			}
		}
	}
	ip := parseClientIP(r.RemoteAddr)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// AllowClient 判断客户端地址是否允许接入。
//
// addr 可以是 RemoteAddr 原文（"1.2.3.4:5678"、"[::1]:99"）、裸 IP 或空串。
// 语义：
//   - ClientDeny 命中 → 拒绝；
//   - ClientAllow 为空 → 放行（不限制）；非空时必须在其中；
//   - 两个列表都为空 → 放行（未配置客户端规则）；
//   - 配了规则但 addr 解析不出 IP → 拒绝（fail-closed，不放行未知来源）。
func (T *SiteConnect) AllowClient(addr string) bool {
	if T == nil {
		return true
	}
	if len(T.ClientAllow) == 0 && len(T.ClientDeny) == 0 {
		return true
	}
	ip := parseClientIP(addr)
	if ip == nil {
		return false
	}
	for _, rule := range T.ClientDeny {
		if clientRuleMatch(rule, ip) {
			return false
		}
	}
	if len(T.ClientAllow) == 0 {
		return true
	}
	for _, rule := range T.ClientAllow {
		if clientRuleMatch(rule, ip) {
			return true
		}
	}
	return false
}

// parseClientIP 解析客户端地址（RemoteAddr 形态），容忍 host:port、"[]" 包裹与 zone。
func parseClientIP(s string) net.IP {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	return parseRuleIP(s)
}

// parseRuleIP 解析规则里的 IP 字面量（不含端口），容忍 "[]" 包裹与 IPv6 zone。
func parseRuleIP(s string) net.IP {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "[]")
	if i := strings.IndexByte(s, '%'); i >= 0 {
		s = s[:i]
	}
	return net.ParseIP(s)
}

// lastHeaderIP 从 "a, b, c" 这类代理头里取最后一个可解析的 IP（最靠近本服务的一跳）。
func lastHeaderIP(v string) net.IP {
	if v == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		if ip := parseClientIP(parts[i]); ip != nil {
			return ip
		}
	}
	return nil
}

// clientRuleMatch 匹配单条客户端 IP 规则（大小写、首尾空白不敏感）。
//
// 支持：*（任意地址）、CIDR（10.0.0.0/8、2001:db8::/32）、点分/十六进制掩码
// （10.0.0.0/255.0.0.0、2001:db8::/ffff:ffff::）、通配符（192.168.*.*、10.*.*.*）、
// 区间（10.0.0.1-10.0.0.50）、裸 IP（127.0.0.1、::1、[::1]）。
func clientRuleMatch(rule string, ip net.IP) bool {
	if ip == nil {
		return false
	}
	rule = strings.ToLower(strings.TrimSpace(rule))
	switch {
	case rule == "":
		return false
	case rule == "*":
		return true
	case strings.Contains(rule, "/"): // CIDR 或掩码
		return clientMatchMask(rule, ip)
	case strings.Contains(rule, "-"): // 区间（IPv6 字面量里没有 '-'，不会误判）
		return clientMatchRange(rule, ip)
	case strings.Contains(rule, "*"): // 通配符（仅 IPv4 四段）
		return clientMatchWildcard(rule, ip)
	default: // 裸 IP
		if r := parseRuleIP(rule); r != nil {
			return r.Equal(ip)
		}
		return false
	}
}

// clientMatchMask 匹配 "IP/位数"（CIDR）或 "IP/掩码"（点分、十六进制）写法。
func clientMatchMask(rule string, ip net.IP) bool {
	if _, ipnet, err := net.ParseCIDR(rule); err == nil { // 前缀长度写法
		return ipnet.Contains(ip)
	}
	i := strings.IndexByte(rule, '/')
	if i < 0 {
		return false
	}
	base, mask := parseRuleIP(rule[:i]), parseRuleIP(rule[i+1:])
	if base == nil || mask == nil {
		return false
	}
	base, mask, ip = sameIPFamily(base, mask, ip)
	if base == nil || mask == nil || ip == nil {
		return false
	}
	m := net.IPMask(mask)
	if _, total := m.Size(); total != len(m)*8 {
		return false // 非连续掩码（Size 对这类掩码返回 0,0）
	}
	return ip.Mask(m).Equal(base.Mask(m))
}

// clientMatchRange 匹配 "起始IP-结束IP" 区间（两端必须同族）。
func clientMatchRange(rule string, ip net.IP) bool {
	lo, hi, ok := strings.Cut(rule, "-")
	if !ok {
		return false
	}
	a, b := parseRuleIP(lo), parseRuleIP(hi)
	if a == nil || b == nil {
		return false
	}
	a, b, ip = sameIPFamily(a, b, ip)
	if a == nil || b == nil || ip == nil {
		return false
	}
	return bytes.Compare(a, ip) <= 0 && bytes.Compare(ip, b) <= 0
}

// clientMatchWildcard 匹配 IPv4 四段通配符（每段 '*' 或 0-255）。
func clientMatchWildcard(rule string, ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	parts := strings.Split(rule, ".")
	if len(parts) != 4 {
		return false
	}
	for i, p := range parts {
		if p == "*" {
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || n > 255 || int(ip4[i]) != n {
			return false
		}
	}
	return true
}

// sameIPFamily 把三个 IP 统一到同一地址族（能表示为 IPv4 就都用 4 字节）。
// 无法统一时返回三个 nil。
func sameIPFamily(a, b, c net.IP) (net.IP, net.IP, net.IP) {
	if a4, b4, c4 := a.To4(), b.To4(), c.To4(); a4 != nil && b4 != nil && c4 != nil {
		return a4, b4, c4
	}
	a16, b16, c16 := a.To16(), b.To16(), c.To16()
	if a16 == nil || b16 == nil || c16 == nil {
		return nil, nil, nil
	}
	return a16, b16, c16
}

// validClientRule 校验单条客户端 IP 规则的语法（调用前无需预处理）。
//
// 合法形式：*、CIDR、点分/十六进制掩码、IPv4 四段通配符、同族区间、裸 IP。
func validClientRule(rule string) error {
	rule = strings.ToLower(strings.TrimSpace(rule))
	switch {
	case rule == "":
		return errors.New("规则不能为空")
	case rule == "*":
		return nil
	case strings.Contains(rule, "/"): // CIDR 或掩码
		if _, _, err := net.ParseCIDR(rule); err == nil {
			return nil
		}
		i := strings.IndexByte(rule, '/')
		base, mask := parseRuleIP(rule[:i]), parseRuleIP(rule[i+1:])
		if base == nil {
			return fmt.Errorf("掩码规则的基地址无效: %q", rule[:i])
		}
		if mask == nil {
			return fmt.Errorf("掩码无效: %q", rule[i+1:])
		}
		if base4, mask4 := base.To4(), mask.To4(); (base4 == nil) != (mask4 == nil) {
			return fmt.Errorf("掩码与地址族不一致: %q", rule)
		} else if base4 != nil {
			mask = mask4 // IPv4 掩码统一成 4 字节，否则 Size() 按 16 字节判定为不连续
		} else {
			mask = mask.To16()
		}
		if _, total := net.IPMask(mask).Size(); total == 0 {
			return fmt.Errorf("掩码不连续: %q", rule[i+1:])
		}
	case strings.Contains(rule, "-"): // 区间
		lo, hi, _ := strings.Cut(rule, "-")
		a, b := parseRuleIP(lo), parseRuleIP(hi)
		if a == nil {
			return fmt.Errorf("区间起始地址无效: %q", lo)
		}
		if b == nil {
			return fmt.Errorf("区间结束地址无效: %q", hi)
		}
		if (a.To4() == nil) != (b.To4() == nil) {
			return fmt.Errorf("区间两端地址族不一致: %q", rule)
		}
		if bytes.Compare(a.To16(), b.To16()) > 0 {
			return fmt.Errorf("区间起始地址大于结束地址: %q", rule)
		}
	case strings.Contains(rule, "*"): // IPv4 四段通配符
		parts := strings.Split(rule, ".")
		if len(parts) != 4 {
			return fmt.Errorf("通配符需写满 IPv4 四段（如 192.168.*.*）: %q", rule)
		}
		for _, p := range parts {
			if p == "*" {
				continue
			}
			if n, err := strconv.Atoi(p); err != nil || n < 0 || n > 255 || p == "" {
				return fmt.Errorf("通配符段无效: %q", p)
			}
		}
	default:
		if parseRuleIP(rule) == nil {
			return fmt.Errorf("IP 无效: %q", rule)
		}
	}
	return nil
}

type SitePublic struct {
	Header  map[string]SiteHeader   `yaml:"Header"`
	Session map[string]SiteSession  `yaml:"Session"`
	Plugin  SitePlugins             `yaml:"Plugin"`
	Forward map[string]SiteForwards `yaml:"Forward"`
	Proxy   map[string]SiteProxy    `yaml:"Proxy"`
	Dynamic map[string]SiteDynamic  `yaml:"Dynamic"`
	Connect []SiteConnect           `yaml:"Connect"` // CONNECT 隧道网关（组级）
}

// ConfigSiteSession 将公共 Session 配置合并到 origin（公共为底，origin 非零字段覆盖）。
func (T *SitePublic) ConfigSiteSession(origin *SiteSession, handle HandleFunc) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	if T.Session == nil {
		return false
	}
	c, ok := T.Session[origin.PublicName]
	if !ok {
		return false
	}

	var nc SiteSession
	if publicCopy(&nc, &c, origin, handle) {
		*origin = nc
		return true
	}
	return false
}

// ConfigSiteHeader 将公共 Header 配置合并到 origin（公共为底，origin 非零字段覆盖）。
func (T *SitePublic) ConfigSiteHeader(origin *SiteHeader, handle HandleFunc) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}

	if T.Header == nil {
		return false
	}
	c, ok := T.Header[origin.PublicName]
	if !ok {
		return false
	}
	var nc SiteHeader
	if publicCopy(&nc, &c, origin, handle) {
		*origin = nc
		return true
	}
	return false
}

// ConfigSiteForward 将公共 Forward 列表追加到 origin.List。
// 与其它 Config* 不同：采用追加语义（公共规则在前或后由调用方 List 初始内容决定），
// 且不覆盖 origin 已有项。合并时会复制元素并清空运行时字段 forwardWriter，避免共享可变状态。
// handle 保留签名以兼容既有调用方；转发列表为切片追加，不走字段级深拷贝过滤。
func (T *SitePublic) ConfigSiteForward(origin *SiteForwards, handle HandleFunc) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	if T.Forward == nil {
		return false
	}
	c, ok := T.Forward[origin.PublicName]
	if !ok || len(c.List) == 0 {
		return ok // 找到但为空列表时仍视为“引用成功”，与旧行为接近
	}
	srcList := c.List
	copied := make([]SiteForward, len(srcList))
	for i := range srcList {
		copied[i] = srcList[i]
		// Path / ExcludePath 为切片，浅拷贝 header 后仍共享底层数组；
		// 配置通常只读，若需完全隔离可再 copy。此处做防御性拷贝以提升并发安全。
		if n := len(copied[i].Path); n > 0 {
			copied[i].Path = append([]string(nil), srcList[i].Path...)
		}
		if n := len(copied[i].ExcludePath); n > 0 {
			copied[i].ExcludePath = append([]string(nil), srcList[i].ExcludePath...)
		}
	}
	origin.List = append(origin.List, copied...)
	return true
}

// ConfigSiteDynamic 将公共 Dynamic 配置合并到 origin。
// 规则：以公共配置为底，origin 中非零字段覆盖公共配置，结果写回 origin。
// 返回 true 表示成功合并；PublicName 为空、未找到或拷贝失败时返回 false。
func (T *SitePublic) ConfigSiteDynamic(origin *SiteDynamic, handle HandleFunc) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	if T.Dynamic == nil {
		return false
	}
	c, ok := T.Dynamic[origin.PublicName]
	if !ok {
		return false
	}
	var nc SiteDynamic
	if publicCopy(&nc, &c, origin, handle) {
		*origin = nc
		return true
	}
	return false
}

// ConfigSiteProxy 将公共 Proxy 配置合并到 origin（公共为底，origin 非零字段覆盖）。
//
// 合并前会深拷贝公共配置，避免站点之间共享 Protocols/TLS 引用。
// 未找到或参数非法时返回 false。
func (T *SitePublic) ConfigSiteProxy(origin *SiteProxy, handle HandleFunc) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	if T.Proxy == nil {
		return false
	}
	c, ok := T.Proxy[origin.PublicName]
	if !ok {
		return false
	}

	cCloned := c.clone()
	if builtin.CopyStructDeep(cCloned, origin, configExclude(handle)) == nil {
		*origin = *cCloned
		return true
	}
	return false
}

// ConfigSitePlugin 按 kind（"rpc" / "http"，大小写不敏感）与 PublicName 合并公共插件配置到 origin。
// 补全原结构体存在 Plugin 字段却无对应合并入口的功能盲区。
// 未找到或参数非法时返回 false。
func (T *SitePublic) ConfigSitePlugin(origin *SitePlugin, name string, handle HandleFunc) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	var ok bool
	switch {
	case equalFoldASCII(name, "rpc"):
		ok = T.Plugin.ConfigSitePluginRPC(origin, handle)
	case equalFoldASCII(name, "http"):
		ok = T.Plugin.ConfigSitePluginHTTP(origin, handle)
	}
	return ok
}

// equalFoldASCII 仅处理 ASCII 的大小写不敏感比较，避免引入 strings 包额外依赖路径差异，跨平台行为一致。
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// Sites 站点集合
type Sites struct {
	Public SitePublic `yaml:"Public"`
	Site   []Site     `yaml:"Site"` // 站点
}

// ServerTLSFile 证书文件对
type ServerTLSFile struct {
	CertFile string `yaml:"CertFile"` // 证书文件
	KeyFile  string `yaml:"KeyFile"`  // key 文件地址
}

// ServerTLS TLS 相关配置
type ServerTLS struct {
	RootCAs                     []ServerTLSFile `yaml:"RootCAs"`                     // 服务端证书文件
	NextProtos                  []string        `yaml:"NextProtos"`                  // http版本
	CipherSuites                []uint16        `yaml:"CipherSuites"`                // 密码套件（仅影响 TLS 1.0–1.2；TLS 1.3 由运行时固定安全套件处理，不可配置）
	SessionTicketsDisabled      bool            `yaml:"SessionTicketsDisabled"`      // 设置为 true 可禁用会话票证 (恢复) 支持。设置为 false 时，会话票证 (恢复) 支持将被启用。
	DynamicRecordSizingDisabled bool            `yaml:"DynamicRecordSizingDisabled"` // 禁用TLS动态记录自适应大小
	MinVersion                  uint16          `yaml:"MinVersion"`                  // 最小SSL/TLS版本。如果为零，则SSLv3的被取为最小（现代 Go 实际最低为 TLS 1.0，推荐 TLS 1.2+）。
	MaxVersion                  uint16          `yaml:"MaxVersion"`                  // 最大SSL/TLS版本。如果为零，则该包所支持的最高版本被使用。
	ClientCAs                   []string        `yaml:"ClientCAs"`                   // 客户端拥有的“权威组织”证书的列表。(Server/Client端使用)
}

// CipherSuitesAuto 根据 MinVersion/MaxVersion 自动填充安全密码套件。
// 仅填充 TLS 1.0–1.2 套件；TLS 1.3 套件由 crypto/tls 自动管理且不可配置。
// 注意：若多个 Server 共享同一 *ServerTLS 指针，首次并发调用存在竞态窗口，
// 建议在配置加载阶段单线程调用。方法本身对已填充的 CipherSuites 直接返回。
func (T *ServerTLS) CipherSuitesAuto() {
	if T == nil {
		return
	}
	if T.MaxVersion == 0 {
		T.MaxVersion = tls.VersionTLS13
	}
	// 防止版本倒挂导致空列表
	if T.MinVersion > T.MaxVersion {
		T.MinVersion = T.MaxVersion
	}

	if len(T.CipherSuites) > 0 {
		return // 已有手动配置或已被填充，不覆盖
	}

	// 预分配并本地构建，最后一次性赋值，缩小并发窗口
	suites := tls.CipherSuites()
	out := make([]uint16, 0, len(suites))
	for _, cs := range suites {
		if cs == nil || cs.Insecure {
			continue
		}
		for _, version := range cs.SupportedVersions {
			if version >= T.MinVersion && version <= T.MaxVersion {
				out = append(out, cs.ID)
				break
			}
		}
	}
	T.CipherSuites = out
}

// Server 服务器参数
type Server struct {
	// 引用公共配置后，该结构中的 CC 和 CS 如果也有设置，将会优先使用。
	PublicName                   string     `yaml:"PublicName"`                   // 引用公共配置的名字
	ReadTimeout                  int64      `yaml:"ReadTimeout"`                  // 设置读取超时(毫秒单位)
	WriteTimeout                 int64      `yaml:"WriteTimeout"`                 // 设置写入超时(毫秒单位)
	ReadHeaderTimeout            int64      `yaml:"ReadHeaderTimeout"`            // 读取标头超时(毫秒单位）
	IdleTimeout                  int64      `yaml:"IdleTimeout"`                  // 保持连接空闲超时，如果为0，使用 ReadTimeout,(毫秒单位）
	MaxHeaderBytes               int        `yaml:"MaxHeaderBytes"`               // 如果0，最大请求头的大小，http.DefaultMaxHeaderBytes
	DisableKeepAlives            bool       `yaml:"DisableKeepAlives"`            // 禁止客户端Keep-Alive
	ShutdownConn                 bool       `yaml:"ShutdownConn"`                 // 服务器关闭监听，不会即时关闭正在下载的连接。空闲后再关闭。(默认即时关闭)
	DisableGeneralOptionsHandler bool       `yaml:"DisableGeneralOptionsHandler"` // 如果为真，将“OPTIONS *”请求传递给处理程序，否则响应 200 OK 和 Content-Length: 0。
	TLS                          *ServerTLS `yaml:"TLS"`                          // TLS
}

// Conn 连接相关参数
type Conn struct {
	// 引用公共配置后，该以结构中的CC和CS如果也有设置，将会使用优先使用。
	PublicName       string `yaml:"PublicName"`       // 引用公共配置的名字
	Deadline         int64  `yaml:"Deadline"`         // 设置读写超时(毫秒单位)
	WriteDeadline    int64  `yaml:"WriteDeadline"`    // 设置写入超时(毫秒单位)
	ReadDeadline     int64  `yaml:"ReadDeadline"`     // 设置读取超时(毫秒单位)
	DisableKeepAlive bool   `yaml:"DisableKeepAlive"` // 禁止长连接
	KeepAlivePeriod  int64  `yaml:"KeepAlivePeriod"`  // 保持连接超时(毫秒单位)
	Linger           int    `yaml:"Linger"`           // 连接关闭后，等待发送或待确认的数据（秒单位)。如果 sec > 0，经过sec秒后，所有剩余的未发送数据都可能会被丢弃。则与sec < 0 一样在后台发送数据。
	Delay            bool   `yaml:"Delay"`            // 设置操作系统是否延迟发送数据包,(false 无延迟)
	ReadBuffer       int    `yaml:"ReadBuffer"`       // 在缓冲区读取数据大小
	WriteBuffer      int    `yaml:"WriteBuffer"`      // 写入数据到缓冲区大小
}

// ServerPublic 公共服务器配置
type ServerPublic struct {
	CC map[string]Conn   `yaml:"CC"` // 连接设置
	CS map[string]Server `yaml:"CS"` // 服务器设置
}

// ConfigConn 将公共连接配置合并到 origin（origin 非零字段优先）。
// 返回 true 表示成功合并。并发安全（读锁保护 map 查找）。
func (T *ServerPublic) ConfigConn(origin *Conn, handle func(name string, dsc, src reflect.Value) bool) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	if T.CC == nil {
		return false
	}

	c, ok := T.CC[origin.PublicName]
	if !ok {
		return false
	}

	var nc Conn
	if publicCopy(&nc, &c, origin, handle) {
		*origin = nc
		return true
	}
	return false
}

// ConfigServer 优化版本（关键改动）
func (T *ServerPublic) ConfigServer(origin *Server, handle func(name string, dsc, src reflect.Value) bool) bool {
	if T == nil || origin == nil || origin.PublicName == "" {
		return false
	}
	if T.CS == nil {
		return false
	}

	c, ok := T.CS[origin.PublicName]
	if !ok {
		return false
	}

	var nc Server
	if publicCopy(&nc, &c, origin, handle) {
		*origin = nc
		// 现在 Auto 只修改副本，不会影响公共配置
		if origin.TLS != nil && len(origin.TLS.CipherSuites) == 0 {
			origin.TLS.CipherSuitesAuto()
		}
		return true
	}
	return false
}

// Listen 监听配置
type Listen struct {
	Status bool   `yaml:"Status"` // 状态，是否启动此服务器
	CC     Conn   `yaml:"CC"`     // 连接设置
	CS     Server `yaml:"CS"`     // 服务器设置
}

// Servers 服务器集合
type Servers struct {
	Public ServerPublic      `yaml:"Public"`
	Listen map[string]Listen `yaml:"Listen"`
}

// Config 配置
type Config struct {
	Servers Servers      `yaml:"Servers"` // 服务器集
	Sites   Sites        `yaml:"Sites"`   // 站点集
	mu      sync.RWMutex `yaml:"-"`       // 保护并发解析与修改（未导出）
}

// ParseFile 解析服务器配置文件，一个 JSON 格式的文件。
//
//	参：
//	  file string     文件
//	返：
//	  error           错误，如果文件无法打开，或无法解析的情况
func (T *Config) ParseFile(file string) error {
	T.mu.Lock()
	defer T.mu.Unlock()
	return T.parseFileLocked(file)
}

func (T *Config) ParseFiles(file string) error {
	T.mu.Lock()
	defer T.mu.Unlock()

	// 任一主配置或子配置失败时，不能留下已经写入 T 的半份配置。
	var next Config
	if err := next.parseFileLocked(file); err != nil {
		return err
	}

	dir := filepath.Dir(file)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read config dir %q: %w", dir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !isSubConfigName(entry.Name()) {
			continue
		}
		if err := loadSubConf(filepath.Join(dir, entry.Name()), &next); err != nil {
			return err
		}
	}

	// Config 内含 RWMutex，不能对 T 做整体赋值。
	for _, c := range next.Sites.Public.Connect {
		if err := c.Validate(); err != nil {
			return err
		}
	}
	T.Servers = next.Servers
	T.Sites = next.Sites
	return nil
}

// ParseReader 解析服务器配置数据，一个 JSON 格式的数据。
//
//	参：
//	  r   io.Reader       读接口
//	返：
//	  error               错误，如果无法解析的情况
func (T *Config) ParseReader(r io.Reader) error {
	T.mu.Lock()
	defer T.mu.Unlock()

	var tmp Config
	if err := json.NewDecoder(r).Decode(&tmp); err != nil {
		return fmt.Errorf("decode config reader: %w", err)
	}
	for _, c := range tmp.Sites.Public.Connect {
		if err := c.Validate(); err != nil {
			return fmt.Errorf("decode config reader: %w", err)
		}
	}
	// 整份替换，避免 Decode 进已有 map 时残留已删除的键。
	T.Servers = tmp.Servers
	T.Sites = tmp.Sites
	T.ensureMaps()
	return nil
}

// parseFileLocked 内部使用（调用方必须已持有写锁）
func (T *Config) parseFileLocked(file string) error {
	lower := strings.ToLower(file)
	// 子配置按子配置逻辑处理
	if isSubConfigName(lower) {
		return loadSubConf(file, T)
	}

	ext := filepath.Ext(lower)
	if ext == "" {
		return fmt.Errorf("config file %q: unknown extension", file)
	}

	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("open config file %q: %w", file, err)
	}
	defer f.Close()

	var tmp Config
	if err := decodeByExt(ext, f, &tmp); err != nil {
		return fmt.Errorf("decode config file %q: %w", file, err)
	}
	for _, c := range tmp.Sites.Public.Connect {
		if err := c.Validate(); err != nil {
			return fmt.Errorf("decode config file %q: %w", file, err)
		}
	}

	T.Servers = tmp.Servers
	T.Sites = tmp.Sites
	T.ensureMaps()
	return nil
}

// ensureMaps 保证本包会写入的 map 已初始化，防止 nil map 赋值 panic
func (T *Config) ensureMaps() {
	if T.Servers.Listen == nil {
		T.Servers.Listen = make(map[string]Listen)
	}
	// 仅初始化 Listen 不够；子配置合并与 Public 查找在 map 为 nil 时虽可读，
	// 但后续若对 Public 模板做写回或扩展加载会 panic。解析完成后统一兜底。
	if T.Servers.Public.CC == nil {
		T.Servers.Public.CC = make(map[string]Conn)
	}
	if T.Servers.Public.CS == nil {
		T.Servers.Public.CS = make(map[string]Server)
	}
	if T.Sites.Public.Header == nil {
		T.Sites.Public.Header = make(map[string]SiteHeader)
	}
	if T.Sites.Public.Session == nil {
		T.Sites.Public.Session = make(map[string]SiteSession)
	}
	if T.Sites.Public.Forward == nil {
		T.Sites.Public.Forward = make(map[string]SiteForwards)
	}
	if T.Sites.Public.Dynamic == nil {
		T.Sites.Public.Dynamic = make(map[string]SiteDynamic)
	}
	if T.Sites.Public.Plugin.RPC == nil {
		T.Sites.Public.Plugin.RPC = make(map[string]SitePlugin)
	}
	if T.Sites.Public.Plugin.HTTP == nil {
		T.Sites.Public.Plugin.HTTP = make(map[string]SitePlugin)
	}
}

// ParseReaderTOML 以严格模式解析 TOML 文件。
func (T *Config) ParseReaderTOML(r io.Reader) error {
	T.mu.Lock()
	defer T.mu.Unlock()

	d := toml.NewDecoder(r)
	d.DisallowUnknownFields()
	var tmp Config
	if err := d.Decode(&tmp); err != nil {
		return fmt.Errorf("strict decode toml %w", err)
	}
	T.Servers = tmp.Servers
	T.Sites = tmp.Sites
	T.ensureMaps()
	return nil
}

// ParseReaderYAML 以严格模式解析 YAML 数据。
// 与 ParseReaderTOML 行为对齐：拒绝未知字段。
func (T *Config) ParseReaderYAML(r io.Reader) error {
	T.mu.Lock()
	defer T.mu.Unlock()

	d := yaml.NewDecoder(r, yaml.DisallowUnknownField())
	var tmp Config
	if err := d.Decode(&tmp); err != nil {
		return fmt.Errorf("strict decode yaml: %w", err)
	}
	T.Servers = tmp.Servers
	T.Sites = tmp.Sites
	T.ensureMaps()
	return nil
}

// http.Transport 的超时基线，取自 http.DefaultTransport。
// 保证"配置为 0 等于 Go 默认值"，既不是 0=永不超时，也不会残留上一次的配置。
var httpTransportTimeout = func() (t struct {
	tlsHandshake   time.Duration
	responseHeader time.Duration
	idleConn       time.Duration
	expectContinue time.Duration
},
) {
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		t.tlsHandshake = dt.TLSHandshakeTimeout
		t.responseHeader = dt.ResponseHeaderTimeout
		t.idleConn = dt.IdleConnTimeout
		t.expectContinue = dt.ExpectContinueTimeout
	}
	return
}()

func timeoutOr(ms int64, def time.Duration) time.Duration {
	if ms <= 0 {
		return def
	}
	return millis(ms)
}

// configHTTPClient 配置HTTP插件客户端。
//
// 并发说明：
//   - 本函数本身不保证并发安全，调用方需确保同一 *vweb.PluginHTTPClient 不被并发配置。
//   - 配置完成后，*http.Transport 是并发安全的，可被多个 goroutine 共享使用。
//   - 所有切片与 Header 均做了独立拷贝，避免与 conf 共享底层数据产生数据竞争。
func configHTTPClient(c *vweb.PluginHTTPClient, conf *SitePlugin) error {
	if c == nil || conf == nil {
		return fmt.Errorf("configHTTPClient: c or conf is nil")
	}

	c.Addr = conf.Addr
	c.Host = conf.Host
	c.Scheme = conf.Scheme

	// ---------- Dialer 配置 ----------
	if c.Dialer == nil {
		c.Dialer = new(net.Dialer)
	}

	if conf.LocalAddr != "" {
		// 支持 "IP:port"、"host:port" 或纯 IP/主机名（自动补端口 0）。
		// 跨平台兼容：优先 tcp，失败再尝试 tcp4/tcp6。
		addr := conf.LocalAddr
		if _, _, err := net.SplitHostPort(addr); err != nil {
			// 无端口时补 :0（兼容 IPv4/IPv6 字面量及主机名）
			addr = net.JoinHostPort(addr, "0")
		}

		var (
			netTCPAddr *net.TCPAddr
			lastErr    error
		)
		for _, network := range []string{"tcp", "tcp4", "tcp6"} {
			resolved, err := net.ResolveTCPAddr(network, addr)
			if err == nil {
				netTCPAddr = resolved
				lastErr = nil
				break
			}
			lastErr = err
		}
		if lastErr != nil {
			return fmt.Errorf("ConfigSitePlugin.LocalAddr 地址无法解析(%s)。格式应为 111.222.333.444:0 或 www.example.com:0，错误: %v", conf.LocalAddr, lastErr)
		}
		c.Dialer.LocalAddr = netTCPAddr
	} else {
		// 复用 Dialer 时若新配置清空 LocalAddr，必须复位，否则旧地址残留。
		c.Dialer.LocalAddr = nil
	}

	// 超时单位统一为毫秒；零值表示使用系统/Go 默认行为（不强制覆盖）。
	c.Dialer.Timeout = millis(conf.Timeout)
	c.Dialer.KeepAlive = millis(conf.KeepAlive)
	c.Dialer.FallbackDelay = millis(conf.FallbackDelay)

	// ---------- Transport 配置 ----------
	if c.Tr == nil {
		if dt, ok := http.DefaultTransport.(*http.Transport); ok {
			// 支持从环境变量读取代理（HTTP_PROXY / HTTPS_PROXY / NO_PROXY）。
			c.Tr = dt.Clone() // Clone 已带 ProxyFromEnvironment
		} else {
			c.Tr = &http.Transport{Proxy: http.ProxyFromEnvironment}
		}
	}

	if conf.ProxyURL != "" {
		u, err := url.Parse(conf.ProxyURL)
		if err != nil {
			return fmt.Errorf("代理地址无效 ConfigSitePlugin.ProxyURL(%s): %v", conf.ProxyURL, err)
		}
		c.Tr.Proxy = http.ProxyURL(u)
	} else {
		// 清空 ProxyURL 时应回到环境代理，避免旧 ProxyURL 残留。
		c.Tr.Proxy = http.ProxyFromEnvironment
	}

	c.Tr.DisableKeepAlives = conf.DisableKeepAlives
	c.Tr.DisableCompression = conf.DisableCompression
	if conf.IdeConn > 0 {
		c.Tr.MaxIdleConns = conf.IdeConn
	} // 防止连接池空闲 FD 无上限，长跑服务句柄压力上升
	c.Tr.MaxIdleConnsPerHost = conf.MaxIdleConnsPerHost
	c.Tr.MaxConnsPerHost = conf.MaxConnsPerHost
	c.Tr.MaxResponseHeaderBytes = conf.MaxResponseHeaderBytes
	c.Tr.ReadBufferSize = conf.ReadBufferSize
	c.Tr.WriteBufferSize = conf.WriteBufferSize
	c.Tr.ForceAttemptHTTP2 = conf.ForceAttemptHTTP2

	c.Tr.ResponseHeaderTimeout = timeoutOr(conf.ResponseHeaderTimeout, httpTransportTimeout.responseHeader)
	c.Tr.ExpectContinueTimeout = timeoutOr(conf.ExpectContinueTimeout, httpTransportTimeout.expectContinue)
	c.Tr.IdleConnTimeout = timeoutOr(conf.IdleConnTimeout, httpTransportTimeout.idleConn)
	c.Tr.TLSHandshakeTimeout = timeoutOr(conf.TLSHandshakeTimeout, httpTransportTimeout.tlsHandshake)

	// ProxyConnectHeader 使用 Clone，防止外部修改影响已配置的 Transport（并发安全）。
	if len(conf.ProxyConnectHeader) != 0 {
		c.Tr.ProxyConnectHeader = conf.ProxyConnectHeader.Clone()
	} else {
		c.Tr.ProxyConnectHeader = nil
	}

	// ---------- TLS 配置 ----------
	// 只要 conf.TLS 非空就创建配置（原逻辑强制要求 ServerName 非空，导致其他 TLS 字段失效）。
	tlsConfig, err := conf.TLS.TLSClientConfig()
	if err != nil {
		return err
	}
	c.Tr.TLSClientConfig = tlsConfig

	// ---------- 定向拨号 ----------
	// 只有在配置了 Addr 且未配置代理时，才使用定向拨号。
	if conf.Addr != "" && conf.ProxyURL == "" {
		addr := conf.Addr
		dialer := c.Dialer
		c.Tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, addr)
		}
		if tlsConfig != nil {
			tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsConfig}
			c.Tr.DialTLSContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return tlsDialer.DialContext(ctx, network, addr)
			}
		} else {
			c.Tr.DialTLSContext = nil
		}
	} else {
		// 复用 Transport 时清掉旧的定向拨号，回到标准解析 + 代理逻辑。
		c.Tr.DialContext = nil
		c.Tr.DialTLSContext = nil
	}

	return nil
}

// configRPCClient 快速的配置RPC客户端。
// 该函数是一次性配置操作，调用方应保证同一 *vweb.PluginRPCClient 不会被并发配置。
// 连接池的并发安全与资源回收由 vconnpool.Pool 自身保证。
func configRPCClient(c *vweb.PluginRPCClient, conf *SitePlugin) error {
	if c == nil {
		return fmt.Errorf("configRPCClient: PluginRPCClient 不能为 nil")
	}
	if conf == nil {
		return fmt.Errorf("configRPCClient: SitePlugin 配置不能为 nil")
	}

	// 基本字段赋值
	c.Addr = conf.Addr
	c.Path = conf.Path

	// 确保连接池存在
	if c.ConnPool == nil {
		c.ConnPool = new(vconnpool.Pool)
	}

	var err error

	// 空闲连接数与最大连接数（负值视为 0，表示不限制或禁用复用）
	c.ConnPool.UpdateConfig(func(c *vconnpool.Config) {
		c.IdleConn = max(conf.IdeConn, 0)
		c.MaxConn = max(conf.MaxConn, 0)
		// 确保 Dialer 可用。仅在为 nil 时创建标准 net.Dialer；
		// 若已存在非 *net.Dialer 实现，则拒绝设置超时/本地地址，避免静默破坏用户自定义行为。
		if c.Dialer == nil {
			c.Dialer = new(net.Dialer)
		}
		d, ok := c.Dialer.(*net.Dialer)
		if !ok {
			err = fmt.Errorf("configRPCClient: ConnPool.Dialer 已存在且不是 *net.Dialer，无法安全设置 Timeout/KeepAlive/LocalAddr/FallbackDelay")
			return
		}

		// 设置本地拨号地址（跨平台支持 IPv4/IPv6/域名，纯 IP 或无端口时自动补 :0）
		if conf.LocalAddr != "" {
			localAddr := conf.LocalAddr
			// 判断是否已包含端口：SplitHostPort 失败即表示无端口（或格式不完整）
			if _, _, e := net.SplitHostPort(localAddr); e != nil {
				localAddr = net.JoinHostPort(localAddr, "0") // 自动处理 IPv6 方括号
			}

			netTCPAddr, e := net.ResolveTCPAddr("tcp", localAddr)
			if e != nil {
				err = fmt.Errorf("ConfigSitePlugin.LocalAddr 地址无法解析(%s)：%w。格式应为 IP:0、[IPv6]:0 或 domain:0", conf.LocalAddr, e)
				return
			}
			d.LocalAddr = netTCPAddr
		} else {
			// 清空 LocalAddr 时复位，避免复用池残留旧地址。
			d.LocalAddr = nil
		}

		// 超时相关设置（毫秒 → time.Duration，负值钳制为 0）
		// Timeout/KeepAlive 为 0 表示无超时；FallbackDelay 为 0 时保留 net.Dialer 内部默认 300ms（双栈 Happy Eyeballs）
		timeout := max(conf.Timeout, 0)
		d.Timeout = millis(timeout)

		keepAlive := max(conf.KeepAlive, 0)
		d.KeepAlive = millis(keepAlive)

		fallbackDelay := max(conf.FallbackDelay, 0)
		d.FallbackDelay = millis(fallbackDelay)
	})

	return err
}

// parseConf 读取并反序列化单个配置文件，按后缀选择 JSON 或 TOML。
func parseConf(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read sub-config %q: %w", path, err)
	}

	ext := strings.ToLower(filepath.Ext(path))
	if err := decodeByExt(ext, bytes.NewReader(data), v); err != nil {
		return fmt.Errorf("unmarshal sub-config %q: %w", path, err)
	}
	return nil
}

// loadSubConf 加载并合并子配置（.site.json / .listen.json / .site.toml / .listen.toml / .site.yaml / .listen.yaml / .site.yml / .listen.yml）
// 注意：调用方必须已持有 Config.mu 写锁。
func loadSubConf(path string, conf *Config) error {
	lower := strings.ToLower(path)

	switch {
	case strings.HasSuffix(lower, ".site.json"),
		strings.HasSuffix(lower, ".site.yaml"),
		strings.HasSuffix(lower, ".site.yml"):
		// JSON / YAML 顶层都是数组，直接解码为 []Site
		var incoming []Site
		if err := parseConf(path, &incoming); err != nil {
			return err
		}
		mergeSites(conf, incoming)

	case strings.HasSuffix(lower, ".site.toml"):
		// TOML 的文档根必须是 table，无法表达顶层数组，
		// 因此 .site.toml 的格式为 [[Site]]（顶层数组表）。
		var wrapper struct {
			Site []Site `toml:"Site"`
		}
		if err := parseConf(path, &wrapper); err != nil {
			return err
		}
		mergeSites(conf, wrapper.Site)

	case strings.HasSuffix(lower, ".listen.json"),
		strings.HasSuffix(lower, ".listen.toml"),
		strings.HasSuffix(lower, ".listen.yaml"),
		strings.HasSuffix(lower, ".listen.yml"):
		var incoming map[string]Listen
		if err := parseConf(path, &incoming); err != nil {
			return err
		}
		if len(incoming) == 0 {
			return nil
		}
		if conf.Servers.Listen == nil {
			conf.Servers.Listen = make(map[string]Listen, len(incoming))
		}
		maps.Copy(conf.Servers.Listen, incoming)
	}
	return nil
}

// mergeSites 按 Identity 合并：同名替换、异名追加。
func mergeSites(conf *Config, incoming []Site) {
	if len(incoming) == 0 {
		return
	}

	index := make(map[string]int, len(conf.Sites.Site)+len(incoming))
	for i, site := range conf.Sites.Site {
		index[site.Identity] = i
	}

	for _, site := range incoming {
		if i, ok := index[site.Identity]; ok {
			conf.Sites.Site[i] = site
			continue
		}
		index[site.Identity] = len(conf.Sites.Site)
		conf.Sites.Site = append(conf.Sites.Site, site)
	}
}

// isSubConfigName 判断是否为受支持的子配置文件名。
func isSubConfigName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".site.json") ||
		strings.HasSuffix(lower, ".listen.json") ||
		strings.HasSuffix(lower, ".site.toml") ||
		strings.HasSuffix(lower, ".listen.toml") ||
		strings.HasSuffix(lower, ".site.yaml") ||
		strings.HasSuffix(lower, ".listen.yaml") ||
		strings.HasSuffix(lower, ".site.yml") ||
		strings.HasSuffix(lower, ".listen.yml")
}

// decodeByExt 按文件后缀选择 JSON 或 TOML 解码器。
// 未知后缀回退到 JSON，保持向后兼容。
func decodeByExt(ext string, r io.Reader, v any) error {
	const (
		extJSON = ".json"
		extTOML = ".toml"
		extYAML = ".yaml"
		extYML  = ".yml"
	)
	switch strings.ToLower(ext) {
	case extTOML:
		return toml.NewDecoder(r).Decode(v)
	case extYAML, extYML:
		return yaml.NewDecoder(r).Decode(v) // 普通解析，不启用严格模式
	default:
		return json.NewDecoder(r).Decode(v)
	}
}

// millis 把毫秒转为 Duration，超限时钳制到最大值，避免乘法溢出成负数。
func millis(ms int64) time.Duration {
	if ms <= 0 {
		return 0
	}
	maxMs := int64(time.Duration(1<<63-1) / time.Millisecond)
	if ms > maxMs {
		ms = maxMs
	}
	return time.Duration(ms) * time.Millisecond
}
