package server

// VW-01 回归：DataTimeout:-1 让 idle 变成 0（读写不限），HalfCloseTimeout:-1
// "沿用 idle" 于是把半关闭收尾窗口算成 0；而 watchQuiet 把 <=0 当作"不启用"，
// pipeTunnel/pipeUpgrade 的第二个 <-done 就永久阻塞——每隧道泄漏 2 个 goroutine
// 和 2 条连接。这里锁住两条不变式：
//  1. HalfCloseTimeoutValue(DataTimeoutValue()) 恒为正；
//  2. idle=0（方向上的截止时间全关）时，收尾窗口仍能在 linger 内硬关两端。

import (
	"bufio"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"runtime"
	"testing"
	"time"

	"github.com/456vv/vweb/v3/server/config"
)

// TestHalfCloseTimeoutZero 复现 VW-01 的最短路径：两个 -1 曾算出 0。
func TestHalfCloseTimeoutZero(t *testing.T) {
	c := &config.SiteProxy{DataTimeout: -1, HalfCloseTimeout: -1}
	idle := c.DataTimeoutValue()
	if idle != 0 {
		t.Fatalf("前置条件不成立：DataTimeout:-1 应得 idle=0，实际 %v", idle)
	}
	if got := c.HalfCloseTimeoutValue(); got != 30*time.Second {
		t.Fatalf("半关闭窗口 = %v，期望 30s（0 会让 watchQuiet 退化成 no-op）", got)
	}
}

// TestHalfCloseTimeoutNeverZero 遍历取值组合，确认收尾窗口恒为正，
// 且仍然不超过 idle 上限（原有语义不能回退）。
func TestHalfCloseTimeoutNeverZero(t *testing.T) {
	confs := []*config.SiteProxy{
		nil,
		{},
		{HalfCloseTimeout: -1},
		{HalfCloseTimeout: 1500},
		{HalfCloseTimeout: 600000},
		{DataTimeout: -1},
		{DataTimeout: -1, HalfCloseTimeout: -1},
		{DataTimeout: -1, HalfCloseTimeout: 0},
		{DataTimeout: -1, HalfCloseTimeout: 1},
		{DataTimeout: -1, HalfCloseTimeout: 600000},
		{DataTimeout: 1, HalfCloseTimeout: -1},
		{DataTimeout: 1, HalfCloseTimeout: 1},
		{DataTimeout: 1, HalfCloseTimeout: 600000},
		{DataTimeout: 600000, HalfCloseTimeout: -1},
	}
	for i, c := range confs {
		idle := c.DataTimeoutValue()
		linger := c.HalfCloseTimeoutValue()
		if linger <= 0 {
			t.Errorf("%d, conf=%+v idle=%v → linger=%v，收尾窗口必须 > 0", i, c, idle, linger)
		}
		if idle > 0 && linger > idle {
			t.Errorf("%d, conf=%+v idle=%v → linger=%v，收尾窗口不应超过 idle", i, c, idle, linger)
		}
	}
}

// TestPipeTunnelUnlimitedIdleLinger：DataTimeout:-1 时 idle=0，两个方向的读写
// 截止时间全部关闭，收尾完全依赖收尾窗口。对端拿了数据既不发也不关，
// pipeTunnel 仍须在 linger 内返回，且 goroutine 数回落。
func TestPipeTunnelUnlimitedIdleLinger(t *testing.T) {
	upLn, upCfg := hcListen(t, hcCert(t))
	go func() {
		c, err := upLn.Accept()
		if err != nil {
			return
		}
		tc := tls.Server(c, upCfg)
		if err := tc.Handshake(); err != nil {
			_ = tc.Close()
			return
		}
		_, _ = io.Copy(io.Discard, tc) // 永不主动收尾，等被强关
		_ = tc.Close()
	}()

	clientConn, browser := hcClientPair(t)
	upTLS, err := tls.Dial("tcp", upLn.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("连上游失败: %v", err)
	}
	// 擦掉 CloseWrite：半关闭传不出去，上游永远等不到 EOF。
	var up net.Conn = &hcNoCloseWrite{Conn: upTLS}

	conf := &config.SiteProxy{DataTimeout: -1, HalfCloseTimeout: -1}
	idle := conf.DataTimeoutValue()
	if idle != 0 {
		t.Fatalf("前置条件不成立：idle = %v，期望 0", idle)
	}
	const linger = 150 * time.Millisecond // 用短窗口跑测试，机制与 30s 兜底一致

	base := runtime.NumGoroutine()
	done := make(chan error, 1)
	go func() { done <- pipeTunnel(nil, clientConn, up, idle, linger) }()

	if _, err := browser.Write([]byte("vw01")); err != nil {
		t.Fatalf("写客户端失败: %v", err)
	}
	browser.(*net.TCPConn).CloseWrite()

	select {
	case err := <-done:
		if !errors.Is(err, errHalfCloseUnsupported) {
			t.Errorf("期望 errHalfCloseUnsupported，实际 %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("idle=0 时收尾窗口失效，pipeTunnel 未返回（goroutine/fd 泄漏）")
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		if n := runtime.NumGoroutine(); n <= base {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("goroutine 未回落：base=%d now=%d（泄漏）", base, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestPipeUpgradeUnlimitedIdleLinger：101 升级链路在 idle=0 时同样只靠收尾窗口，
// 上游既不写也不关时必须在 linger 内强制收尾。
func TestPipeUpgradeUnlimitedIdleLinger(t *testing.T) {
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer upLn.Close()

	clientConn, browser := hcClientPair(t)

	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := upLn.Accept(); err == nil {
			accepted <- c
		}
	}()
	up, err := net.Dial("tcp", upLn.Addr().String())
	if err != nil {
		t.Fatalf("连上游失败: %v", err)
	}
	upSrv := <-accepted
	defer upSrv.Close()
	go func() { _, _ = io.Copy(io.Discard, upSrv) }() // 只读不收尾

	bufrw := bufio.NewReadWriter(bufio.NewReader(clientConn), bufio.NewWriter(clientConn))

	conf := &config.SiteProxy{DataTimeout: -1, HalfCloseTimeout: -1}
	idle := conf.DataTimeoutValue()
	const linger = 150 * time.Millisecond

	done := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		if err := pipeUpgrade(bufrw, clientConn, up, idle, linger); err != nil {
			t.Errorf("pipeUpgrade 返回错误: %v", err)
		}
		done <- time.Since(start)
	}()

	if _, err := browser.Write([]byte("upgrade-vw01")); err != nil {
		t.Fatalf("写客户端失败: %v", err)
	}
	browser.(*net.TCPConn).CloseWrite()

	select {
	case d := <-done:
		t.Logf("耗时 %v（idle=%v, linger=%v）", d, idle, linger)
		if d > time.Second {
			t.Errorf("收尾窗口没生效，耗时 %v", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("idle=0 时 pipeUpgrade 未返回，收尾窗口失效")
	}
}
