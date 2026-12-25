package config

import (
	"net"
	"strings"
	"testing"
)

// 合法规则表：校验必须全部通过。
func TestSiteConnect_Validate_OK(t *testing.T) {
	valid := []string{
		"*", "*.*", // 任意主机
		"*:443",                                            // 任意主机、指定端口
		"*.example.com",                                    // 通配子域
		"example.com", "api.internal", "a.b.c.example.com", // 裸主机名
		"example.com:8443", "api.internal:443", "[::1]:443", // host:port
		"127.0.0.1", "10.0.0.1", // 裸 IP
		"::1", "2001:db8::1", // IPv6 字面量
		"10.0.0.0/8", "192.168.0.0/16", "2001:db8::/32", // CIDR
	}
	for _, rule := range valid {
		if err := validConnectRule(rule); err != nil {
			t.Errorf("validConnectRule(%q) 不应报错: %v", rule, err)
		}
	}
}

// 非法规则表：校验必须全部拒绝（防止运行时静默失效）。
func TestSiteConnect_Validate_Bad(t *testing.T) {
	bad := []string{
		"", "   ", // 空 / 纯空白
		"10.0.0.0/33", "10.0.0.0/8x", "2001:db8::/129", // 坏 CIDR
		"*.", "*..com", // 通配后缀无效
		"*:abc", "*:0", "*:99999", "*:70000", // 坏端口
		"example.com:0", "example.com:abc", "example.com:99999",
		"dev.example,com", "exa mple.com", // 坏主机名字符
		"-bad.example.com", "bad-.example.com", "a..b", // 坏标签
		"*.example.com:443", // 通配+端口：匹配逻辑不支持，视为非法
	}
	for _, rule := range bad {
		if err := validConnectRule(rule); err == nil {
			t.Errorf("validConnectRule(%q) 应报错", rule)
		}
	}
}

// VW-11：畸形 Deny 规则必须被校验拒绝（加载期报错），而不是运行时静默失效（fail-open）。
func TestSiteConnect_Validate_DenyTypoRejected(t *testing.T) {
	c := &SiteConnect{Status: true, Allow: []string{"10.0.0.1"}, Deny: []string{"10.0.0.0/33"}}
	err := c.Validate()
	if err == nil {
		t.Fatal("畸形 deny 规则（10.0.0.0/33）应被校验拒绝")
	}
	if !strings.Contains(err.Error(), "10.0.0.0/33") {
		t.Fatalf("错误信息应包含非法规则原文, got: %v", err)
	}
	// Allow 里的裸 * 是合法全匹配，校验应通过。
	if err := (&SiteConnect{Status: true, Allow: []string{"*"}}).Validate(); err != nil {
		t.Fatalf("Allow:* 应合法: %v", err)
	}
}

// connectRuleMatch 的 * 语义。
func TestConnectRuleMatch_Star(t *testing.T) {
	full := func(host, port string) string { return net.JoinHostPort(host, port) }
	cases := []struct {
		rule, host, port string
		want             bool
	}{
		{"*", "a.example.com", "443", true},
		{"*", "10.0.0.1", "22", true},
		{"*.*", "a.example.com", "443", true},
		{"*:443", "a.example.com", "443", true},
		{"*:443", "10.0.0.1", "443", true},
		{"*:443", "a.example.com", "8443", false},
		// 既有语义不回归
		{"*.example.com", "a.example.com", "443", true},
		{"*.example.com", "example.com", "443", false}, // 不含裸域名本身
		{"10.0.0.0/8", "10.1.2.3", "22", true},
		{"10.0.0.0/8", "11.0.0.1", "22", false},
	}
	for _, c := range cases {
		if got := connectRuleMatch(c.rule, c.host, c.port, full(c.host, c.port)); got != c.want {
			t.Errorf("connectRuleMatch(%q, %q, %q) = %v, 期望 %v", c.rule, c.host, c.port, got, c.want)
		}
	}
}

// AllowTarget 集成：* 在 Allow/Deny 中的整体语义。
func TestSiteConnect_AllowTarget_Star(t *testing.T) {
	allowAll := &SiteConnect{Status: true, Allow: []string{"*"}}
	if !allowAll.AllowTarget("a.example.com:443") {
		t.Error("Allow:* 应放行任意目标")
	}
	if !allowAll.AllowTarget("10.0.0.1:22") {
		t.Error("Allow:* 应放行任意目标（IP）")
	}
	denyAll := &SiteConnect{Status: true, Allow: []string{"*"}, Deny: []string{"*"}}
	if denyAll.AllowTarget("a.example.com:443") {
		t.Error("Deny:* 应拒绝所有目标")
	}
	portOnly := &SiteConnect{Status: true, Allow: []string{"*:443"}}
	if !portOnly.AllowTarget("a.example.com:443") {
		t.Error("Allow:*:443 应放行 443 端口")
	}
	if portOnly.AllowTarget("a.example.com:8443") {
		t.Error("Allow:*:443 不应放行 8443 端口")
	}
	// 空白名单 = 全部拒绝（既有语义不回归）。
	if (&SiteConnect{Status: true}).AllowTarget("a.example.com:443") {
		t.Error("空白名单应拒绝")
	}
}

// 解析层校验：ParseReader 遇到非法 Connect 规则应报错，且不污染已解析的配置。
func TestParseReader_InvalidConnectRule(t *testing.T) {
	var c Config
	cfg := `{"Sites":{"Public":{"Connect":[{"Status":true,"Allow":["10.0.0.1"],"Deny":["10.0.0.0/33"]}]}}}`
	if err := c.ParseReader(strings.NewReader(cfg)); err == nil {
		t.Fatal("ParseReader 应拒绝非法 Connect 规则")
	}
	// 失败后配置保持为空（未被半份污染）。
	if len(c.Sites.Public.Connect) > 0 {
		t.Fatal("解析失败后不应留下已应用的 Connect 配置")
	}
}
