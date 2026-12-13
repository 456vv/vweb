package server

// 半关闭传播 + 收尾窗口的回归测试（VW-20 结论：tls.Conn 支持 CloseWrite，
// 真正的兜底是"对端不配合时必须在 linger 内收尾"，而不是等满 idle）。

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

// hcCert 生成一张自签证书，避免测试依赖 test/cer 目录。
func hcCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("生成私钥失败: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "vweb-halfclose"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("签发证书失败: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// hcListen 起一个 TLS 监听。
func hcListen(t *testing.T, cert tls.Certificate) (net.Listener, *tls.Config) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, &tls.Config{Certificates: []tls.Certificate{cert}}
}

// hcClientPair 造一对（服务端视角 conn，客户端 browser）本地连接。
func hcClientPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer ln.Close()

	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	browser, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("拨号失败: %v", err)
	}
	t.Cleanup(func() { _ = browser.Close() })
	return <-accepted, browser
}

// hcNoCloseWrite 只嵌入 net.Conn，模拟"被中间层包装后丢掉 CloseWrite"的连接。
type hcNoCloseWrite struct{ net.Conn }

// TestPipeTunnelHalfCloseTLS：TLS 上游的半关闭必须立刻生效，且反方向数据不丢。
func TestPipeTunnelHalfCloseTLS(t *testing.T) {
	upLn, upCfg := hcListen(t, hcCert(t))
	got := make(chan string, 1)
	go func() {
		c, err := upLn.Accept()
		if err != nil {
			got <- "accept: " + err.Error()
			return
		}
		tc := tls.Server(c, upCfg)
		if err := tc.Handshake(); err != nil {
			got <- "handshake: " + err.Error()
			_ = tc.Close()
			return
		}
		data, _ := io.ReadAll(tc) // 收到 close_notify 才会返回
		_, _ = tc.Write([]byte("bye"))
		_ = tc.Close()
		got <- string(data)
	}()

	clientConn, browser := hcClientPair(t)
	up, err := tls.Dial("tcp", upLn.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("连上游失败: %v", err)
	}

	done := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		if err := pipeTunnel(nil, clientConn, up, 5*time.Second, 30*time.Second); err != nil {
			t.Errorf("pipeTunnel 返回错误: %v", err)
		}
		done <- time.Since(start)
	}()

	if _, err := browser.Write([]byte("hello-tunnel")); err != nil {
		t.Fatalf("写客户端失败: %v", err)
	}
	browser.(*net.TCPConn).CloseWrite()

	reply, _ := io.ReadAll(browser)
	if string(reply) != "bye" {
		t.Errorf("反方向数据 = %q，期望 \"bye\"", string(reply))
	}

	select {
	case d := <-done:
		if d > time.Second {
			t.Errorf("半关闭没有传播，耗时 %v", d)
		}
		t.Logf("耗时 %v，上游收到 %q", d, <-got)
	case <-time.After(3 * time.Second):
		t.Fatal("pipeTunnel 3s 未返回")
	}
}

// TestPipeTunnelLinger：底层没有 CloseWrite 时，必须在 linger 内收尾，而不是等满 idle。
func TestPipeTunnelLinger(t *testing.T) {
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
		_, _ = io.Copy(io.Discard, tc) // 永远等不到 EOF（CloseWrite 被擦除）
		_ = tc.Close()
	}()

	clientConn, browser := hcClientPair(t)
	upTLS, err := tls.Dial("tcp", upLn.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("连上游失败: %v", err)
	}
	var up net.Conn = &hcNoCloseWrite{Conn: upTLS}

	const (
		idle   = 5 * time.Second
		linger = 150 * time.Millisecond
	)
	type result struct {
		d   time.Duration
		err error
	}
	done := make(chan result, 1)
	go func() {
		start := time.Now()
		err := pipeTunnel(nil, clientConn, up, idle, linger)
		done <- result{time.Since(start), err}
	}()

	if _, err := browser.Write([]byte("hello")); err != nil {
		t.Fatalf("写客户端失败: %v", err)
	}
	browser.(*net.TCPConn).CloseWrite()

	select {
	case r := <-done:
		t.Logf("耗时 %v（idle=%v, linger=%v）err=%v", r.d, idle, linger, r.err)
		if r.d > time.Second {
			t.Errorf("收尾窗口没生效，耗时 %v", r.d)
		}
		if !errors.Is(r.err, errHalfCloseUnsupported) {
			t.Errorf("期望 errHalfCloseUnsupported，实际 %v", r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pipeTunnel 3s 未返回，收尾窗口失效")
	}
}

// TestPipeUpgradeLinger：101 升级链路同样受收尾窗口保护。
func TestPipeUpgradeLinger(t *testing.T) {
	upLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	defer upLn.Close()

	clientConn, browser := hcClientPair(t)

	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := upLn.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	up, err := net.Dial("tcp", upLn.Addr().String())
	if err != nil {
		t.Fatalf("连上游失败: %v", err)
	}
	upSrv := <-accepted
	defer upSrv.Close()
	go func() { _, _ = io.Copy(io.Discard, upSrv) }() // 只读不收尾，制造"对端不结束"

	bufrw := bufio.NewReadWriter(bufio.NewReader(clientConn), bufio.NewWriter(clientConn))

	const linger = 150 * time.Millisecond
	done := make(chan time.Duration, 1)
	go func() {
		start := time.Now()
		if err := pipeUpgrade(bufrw, clientConn, up, 5*time.Second, linger); err != nil {
			t.Errorf("pipeUpgrade 返回错误: %v", err)
		}
		done <- time.Since(start)
	}()

	if _, err := browser.Write([]byte("upgrade-bytes")); err != nil {
		t.Fatalf("写客户端失败: %v", err)
	}
	browser.(*net.TCPConn).CloseWrite()

	select {
	case d := <-done:
		t.Logf("耗时 %v（linger=%v）", d, linger)
		if d > time.Second {
			t.Errorf("收尾窗口没生效，耗时 %v", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pipeUpgrade 3s 未返回")
	}
}

// TestPipeTunnelLingerStreaming：半关闭后上游仍在持续推数据时，静默收尾窗口不能截断它。
func TestPipeTunnelLingerStreaming(t *testing.T) {
	upLn, upCfg := hcListen(t, hcCert(t))
	const chunks = 10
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
		_, _ = io.Copy(io.Discard, tc) // 等上行 EOF（半关闭）
		for i := 0; i < chunks; i++ {
			if _, err := tc.Write([]byte("chunk")); err != nil {
				break
			}
			time.Sleep(60 * time.Millisecond) // 总时长远超 linger
		}
		_ = tc.Close()
	}()

	clientConn, browser := hcClientPair(t)
	up, err := tls.Dial("tcp", upLn.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatalf("连上游失败: %v", err)
	}

	go func() {
		if err := pipeTunnel(nil, clientConn, up, 5*time.Second, 150*time.Millisecond); err != nil {
			t.Errorf("pipeTunnel 返回错误: %v", err)
		}
	}()

	if _, err := browser.Write([]byte("req")); err != nil {
		t.Fatalf("写客户端失败: %v", err)
	}
	browser.(*net.TCPConn).CloseWrite()

	browser.SetReadDeadline(time.Now().Add(5 * time.Second))
	data, _ := io.ReadAll(browser)
	if got := string(data); got != strings.Repeat("chunk", chunks) {
		t.Fatalf("反方向被截断：收到 %d 字节，期望 %d", len(got), chunks*len("chunk"))
	}
}
