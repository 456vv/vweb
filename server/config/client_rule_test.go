package config

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 客户端规则合法写法必须全部通过校验。
func TestValidClientRule_OK(t *testing.T) {
	valid := []string{
		"*",
		"127.0.0.1", "10.0.0.1", "::1", "[::1]", "2001:db8::1",
		"10.0.0.0/8", "192.168.1.0/24", "0.0.0.0/0", "2001:db8::/32",
		"10.0.0.0/255.0.0.0", "192.168.0.0/255.255.0.0", "2001:db8::/ffff:ffff::",
		"192.168.*.*", "10.*.*.*", "192.168.1.*", "*.*.*.*",
		"10.0.0.1-10.0.0.50", "2001:db8::1-2001:db8::ff",
		" 10.0.0.1 ", // 首尾空白容错
	}
	for _, rule := range valid {
		if err := validClientRule(rule); err != nil {
			t.Errorf("validClientRule(%q) 不应报错: %v", rule, err)
		}
	}
}

// 非法写法必须在加载期被拒绝（否则 CIDR 打错会 fail-open）。
func TestValidClientRule_Bad(t *testing.T) {
	bad := []string{
		"", "   ",
		"10.0.0.0/33", "10.0.0.0/8x", "2001:db8::/129", "abc/8",
		"10.0.0.0/255.0.255.0", // 掩码不连续
		"10.0.0.0/ffff:ffff::", // 掩码与地址族不一致
		"192.168.*", "192.168.*.*.*", "192.168.1.256", "192.*.1.x",
		"10.0.0.50-10.0.0.1", // 起止倒置
		"10.0.0.1-::1",       // 跨族
		"10.0.0.1-", "-10.0.0.1",
		"dev.example.com", "10.0.0.1:443", "1.2.3", "1.2.3.4.5",
	}
	for _, rule := range bad {
		if err := validClientRule(rule); err == nil {
			t.Errorf("validClientRule(%q) 应报错", rule)
		}
	}
}

// 各模式匹配语义。
func TestClientRuleMatch(t *testing.T) {
	cases := []struct {
		rule, ip string
		want     bool
	}{
		{"*", "1.2.3.4", true},
		{"*", "::1", true},

		{"127.0.0.1", "127.0.0.1", true},
		{"127.0.0.1", "127.0.0.2", false},
		{"::1", "::1", true},
		{"[::1]", "::1", true},

		{"10.0.0.0/8", "10.9.9.9", true},
		{"10.0.0.0/8", "11.9.9.9", false},
		{"192.168.0.0/255.255.0.0", "192.168.7.7", true},
		{"192.168.0.0/255.255.0.0", "192.169.7.7", false},
		{"2001:db8::/32", "2001:db8::1", true},
		{"2001:db8::/ffff:ffff::", "2001:db8:1::9", true},
		{"2001:db8::/ffff:ffff::", "2001:db9::9", false},

		{"192.168.*.*", "192.168.1.9", true},
		{"192.168.*.*", "192.169.1.9", false},
		{"10.*.*.*", "10.255.255.255", true},
		{"192.168.1.*", "192.168.1.0", true},
		{"192.168.*.*", "::1", false}, // 通配符只适用 IPv4

		{"10.0.0.1-10.0.0.50", "10.0.0.1", true},
		{"10.0.0.1-10.0.0.50", "10.0.0.50", true},
		{"10.0.0.1-10.0.0.50", "10.0.0.51", false},

		{"", "1.2.3.4", false},
		{"bad-rule", "1.2.3.4", false},
	}
	for _, c := range cases {
		ip := parseClientIP(c.ip)
		if ip == nil {
			t.Fatalf("测试用例 IP 无法解析: %q", c.ip)
		}
		if got := clientRuleMatch(c.rule, ip); got != c.want {
			t.Errorf("clientRuleMatch(%q, %q) = %v, 期望 %v", c.rule, c.ip, got, c.want)
		}
	}
}

// AllowClient 的放行/拒绝语义。
func TestSiteConnect_AllowClient(t *testing.T) {
	// 未配置客户端规则 = 不限制（保持历史行为，任何来源都放行）。
	if !(&SiteConnect{Status: true}).AllowClient("203.0.113.9:5555") {
		t.Error("未配置客户端规则时应放行")
	}

	// 黑名单优先。
	c := &SiteConnect{
		Status:      true,
		ClientAllow: []string{"10.0.0.0/8", "192.168.*.*"},
		ClientDeny:  []string{"10.1.2.3", "192.168.9.0/24"},
	}
	ok := []string{"10.2.3.4:1000", "192.168.8.8:1000", "10.0.0.1"}
	for _, addr := range ok {
		if !c.AllowClient(addr) {
			t.Errorf("AllowClient(%q) = false, 期望 true", addr)
		}
	}
	denied := []string{"10.1.2.3:1", "192.168.9.9:1", "203.0.113.9:1", "8.8.8.8"}
	for _, addr := range denied {
		if c.AllowClient(addr) {
			t.Errorf("AllowClient(%q) = true, 期望 false", addr)
		}
	}

	// 配了规则却取不到 IP → fail-closed。
	if c.AllowClient("") || c.AllowClient("not-an-ip") {
		t.Error("配了客户端规则但地址无法解析时应拒绝")
	}

	// 仅黑名单时：未命中即放行。
	onlyDeny := &SiteConnect{Status: true, ClientDeny: []string{"203.0.113.0/24"}}
	if !onlyDeny.AllowClient("8.8.8.8:1") {
		t.Error("仅黑名单且未命中时应放行")
	}
	if onlyDeny.AllowClient("203.0.113.5:1") {
		t.Error("仅黑名单命中时应拒绝")
	}

	// 仅白名单时：未命中即拒绝。
	onlyAllow := &SiteConnect{Status: true, ClientAllow: []string{"127.0.0.1"}}
	if !onlyAllow.AllowClient("127.0.0.1:80") {
		t.Error("白名单命中应放行")
	}
	if onlyAllow.AllowClient("127.0.0.2:80") {
		t.Error("白名单未命中应拒绝")
	}
}

// ClientIP：默认用 RemoteAddr，可配置代理头；支持端口/方括号/zone。
func TestSiteConnect_ClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodConnect, "http://example.com", nil)
	r.RemoteAddr = "1.2.3.4:5678"
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 10.0.0.1")
	r.Header.Set("CF-Connecting-IP", "198.51.100.7")

	noHeader := &SiteConnect{Status: true}
	if got := noHeader.ClientIP(r); got != "1.2.3.4" {
		t.Errorf("ClientIP() = %q, 期望 1.2.3.4", got)
	}

	// 多段 XFF 取最靠后（最靠近本服务）的一段。
	xff := &SiteConnect{Status: true, ClientIPHeader: []string{"X-Forwarded-For"}}
	if got := xff.ClientIP(r); got != "10.0.0.1" {
		t.Errorf("ClientIP(XFF) = %q, 期望 10.0.0.1", got)
	}

	// 按配置顺序取第一个命中。
	multi := &SiteConnect{Status: true, ClientIPHeader: []string{"X-Real-IP", "CF-Connecting-IP"}}
	if got := multi.ClientIP(r); got != "198.51.100.7" {
		t.Errorf("ClientIP(multi) = %q, 期望 198.51.100.7", got)
	}

	// IPv6 + zone + 端口。
	r6 := httptest.NewRequest(http.MethodConnect, "http://example.com", nil)
	r6.RemoteAddr = "[fe80::1%eth0]:443"
	if got := noHeader.ClientIP(r6); got != "fe80::1" {
		t.Errorf("ClientIP(v6) = %q, 期望 fe80::1", got)
	}

	// 取不到时为空串，且配了规则时拒绝。
	r3 := httptest.NewRequest(http.MethodConnect, "http://example.com", nil)
	r3.RemoteAddr = ""
	if got := noHeader.ClientIP(r3); got != "" {
		t.Errorf("ClientIP() = %q, 期望空串", got)
	}
	if (&SiteConnect{Status: true, ClientAllow: []string{"*"}}).AllowClient(noHeader.ClientIP(r3)) {
		t.Error("无客户端 IP 时，配了规则应拒绝")
	}
}

// Validate 应覆盖客户端规则，并给出可定位的错误信息。
func TestSiteConnect_Validate_ClientRule(t *testing.T) {
	if err := (&SiteConnect{Status: true, ClientAllow: []string{"192.168.*.*"}}).Validate(); err != nil {
		t.Fatalf("合法客户端规则不应报错: %v", err)
	}

	err := (&SiteConnect{Status: true, ClientDeny: []string{"10.0.0.0/255.0.255.0"}}).Validate()
	if err == nil {
		t.Fatal("掩码不连续的客户端规则应被校验拒绝")
	}
	if !strings.Contains(err.Error(), "客户端规则") || !strings.Contains(err.Error(), "10.0.0.0/255.0.255.0") {
		t.Fatalf("错误信息应标明客户端规则与原文, got: %v", err)
	}

	if err := (&SiteConnect{Status: true, ClientIPHeader: []string{" "}}).Validate(); err == nil {
		t.Fatal("空的 ClientIPHeader 应被校验拒绝")
	}
}

// 解析层：非法客户端规则的配置整份拒绝，且不留下半份状态。
func TestParseReader_InvalidClientRule(t *testing.T) {
	var c Config
	cfg := `{"Sites":{"Public":{"Connect":[{"Status":true,"ClientDeny":["192.168.*"]}]}}}`
	if err := c.ParseReader(strings.NewReader(cfg)); err == nil {
		t.Fatal("ParseReader 应拒绝非法客户端规则")
	}
	if len(c.Sites.Public.Connect) > 0 {
		t.Fatal("解析失败后不应留下已应用的 Connect 配置")
	}

	var ok Config
	okCfg := `{"Sites":{"Public":{"Connect":[{"Status":true,"ClientAllow":["10.0.0.0/8","192.168.*.*"]}]}}}`
	if err := ok.ParseReader(strings.NewReader(okCfg)); err != nil {
		t.Fatalf("合法客户端规则应解析成功: %v", err)
	}
	if got := ok.Sites.Public.Connect[0].ClientAllow; len(got) != 2 {
		t.Fatalf("ClientAllow = %v", got)
	}
}

// 掩码匹配的一致族处理：IPv4 规则不应命中 IPv6 地址。
func TestClientRuleMatch_FamilyIsolation(t *testing.T) {
	v4Any := net.ParseIP("0.0.0.0")
	_ = v4Any
	if clientRuleMatch("0.0.0.0/0", net.ParseIP("2001:db8::1")) {
		t.Error("IPv4 /0 不应命中 IPv6 地址")
	}
	if clientRuleMatch("::/0", net.ParseIP("10.0.0.1")) {
		t.Error("IPv6 /0 不应命中 IPv4 地址")
	}
	if !clientRuleMatch("::/0", net.ParseIP("2001:db8::1")) {
		t.Error("IPv6 /0 应命中 IPv6 地址")
	}
}
