package server

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/456vv/vweb/v3"
	"github.com/456vv/vweb/v3/server/config"
)

// 本文件验证方案 A：Close 先关闸（拒绝新请求）→ 停止监听 → 排空在途请求 →
// 才释放站点/会话资源。在途请求用 CONNECT 隧道模拟：
//   - 隧道走 serveHTTP，属于 hijack 长连接，http.Server.Shutdown 不会等待它；
//   - 只要隧道目标（target）不关闭，handler 就一直留在 serveHTTP 里，
//     因此可精确控制“请求何时结束”，且不依赖本地文件与符号链接解析。

// tunnelObs 控制一次在途隧道。
type tunnelObs struct {
	ready  chan struct{} // CONNECT 已建立、目标已接收连接
	stop   chan struct{} // 关闭目标端
	client net.Conn      // 客户端连接（隧道另一端）
	once   sync.Once
}

// release 结束隧道：两端都关，pipeTunnel 的两个方向才会一起收尾（幂等）。
func (T *tunnelObs) release() {
	T.once.Do(func() {
		close(T.stop)
		if T.client != nil {
			_ = T.client.Close()
		}
	})
}

// newDrainTunnel 启动：目标 TCP 服务（只接受、不主动关闭）+ 服务组 + 一个已建立的 CONNECT 隧道。
func newDrainTunnel(t *testing.T, shutdownConn bool) (*Group, *vweb.Site, *tunnelObs) {
	t.Helper()

	obs := &tunnelObs{ready: make(chan struct{}), stop: make(chan struct{})}

	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = target.Close() })

	accepted := make(chan struct{})
	go func() {
		conn, err := target.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		close(accepted)
		<-obs.stop // 由测试决定何时结束，模拟“慢上游”
	}()

	g := NewGroup()
	pc, err := newProxyClient("default", config.SiteProxy{})
	if err != nil {
		t.Fatal(err)
	}
	g.def.Store(&proxySet{byName: map[string]*proxyClient{"default": pc}})
	g.connect.Store(&[]config.SiteConnect{{Status: true, Allow: []string{"127.0.0.1"}, Proxy: "default"}})

	// 站点与会话：用于观察“关闭时是否提前释放会话”。
	site := g.sitePool.NewSite("A")
	site.Sessions().Configure(func(ss *vweb.Sessions) {
		ss.Name = "VID"
		ss.Expired = 0
	})
	site.Sessions().Set("tok", new(vweb.Session)).Set("user", 42)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	srv := &Server{
		Addr:   l.Addr().String(),
		Server: &http.Server{Handler: http.HandlerFunc(g.serveHTTP)},
	}
	srv.cServer = &config.Server{ShutdownConn: shutdownConn}
	g.srvMan.Set(l.Addr().String(), srv)
	go srv.Serve(l)

	client, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	obs.client = client
	t.Cleanup(func() {
		obs.release()
		_ = client.Close()
	})
	_ = client.SetDeadline(time.Now().Add(10 * time.Second))

	targetAddr := target.Addr().String()
	if _, err := fmt.Fprintf(client, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", targetAddr, targetAddr); err != nil {
		t.Fatalf("写 CONNECT 失败: %v", err)
	}
	br := bufio.NewReader(client)
	if code := readTunnelHead(t, br); code != http.StatusOK {
		t.Fatalf("CONNECT code = %d, 期望 200", code)
	}

	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("目标端未收到隧道连接")
	}
	close(obs.ready)
	return g, site, obs
}

// 默认（ShutdownConn=false）：http.Server.Close 只断链，不会等 handler；
// Close 必须自己等完在途隧道，之后才释放会话。
func TestGroupCloseWaitsInflightTunnel(t *testing.T) {
	g, site, obs := newDrainTunnel(t, false)

	if _, ok := site.Sessions().Get("tok"); !ok {
		t.Fatal("在途期间会话应存在")
	}

	closed := make(chan struct{})
	go func() {
		_ = g.Close()
		close(closed)
	}()

	select {
	case <-closed:
		t.Fatal("Close 未等待 hijack 隧道（Shutdown/Close 都不会等 hijack 连接）")
	case <-time.After(150 * time.Millisecond):
	}

	if n := site.Sessions().Len(); n == 0 {
		t.Error("Close 等待在途请求期间不应释放会话")
	}

	obs.release()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("隧道结束后 Close 仍未返回")
	}

	if n := site.Sessions().Len(); n != 0 {
		t.Errorf("Close 返回后会话应被清空，得到 %d", n)
	}
}

// ShutdownConn=true：Shutdown 只等普通连接，hijack 隧道仍要靠门禁排空。
func TestGroupCloseGracefulWaitsInflightTunnel(t *testing.T) {
	g, site, obs := newDrainTunnel(t, true)

	closed := make(chan struct{})
	go func() {
		_ = g.Close()
		close(closed)
	}()

	select {
	case <-closed:
		t.Fatal("ShutdownConn=true 时 Close 仍未等待 hijack 隧道")
	case <-time.After(150 * time.Millisecond):
	}

	if n := site.Sessions().Len(); n == 0 {
		t.Error("Close 等待在途请求期间不应释放会话")
	}

	obs.release()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("隧道结束后 Close 仍未返回")
	}
	if n := site.Sessions().Len(); n != 0 {
		t.Errorf("Close 返回后会话应被清空，得到 %d", n)
	}
}

// 排空超时：Close 在 CloseTimeout 后放弃等待并继续释放资源（不会无限期卡住关闭）。
func TestGroupCloseDrainTimeoutThenReleases(t *testing.T) {
	g, site, obs := newDrainTunnel(t, false)
	g.CloseTimeout = 150 * time.Millisecond

	start := time.Now()
	_ = g.Close()
	elapsed := time.Since(start)

	if elapsed < 140*time.Millisecond || elapsed > 3*time.Second {
		t.Errorf("Close 耗时 %v，预期约等于 CloseTimeout(150ms)", elapsed)
	}
	if n := site.Sessions().Len(); n != 0 {
		t.Errorf("超时后仍应释放会话资源，得到 %d", n)
	}

	// 隧道仍在途，但资源已被释放：这是超时后的已知降级行为（会打印告警）。
	if _, ok := site.Sessions().Get("tok"); ok {
		t.Error("超时关闭后会话不应再可读")
	}
	obs.release()
}

// CloseTimeout<0：显式要求不等待（保留旧的“立即释放”行为，用于进程兜底退出）。
func TestGroupCloseNoWaitWhenTimeoutNegative(t *testing.T) {
	g, site, obs := newDrainTunnel(t, false)
	g.CloseTimeout = -1

	start := time.Now()
	_ = g.Close()
	elapsed := time.Since(start)

	if elapsed > time.Second {
		t.Errorf("CloseTimeout<0 时不应等待在途请求，耗时 %v", elapsed)
	}
	if n := site.Sessions().Len(); n != 0 {
		t.Errorf("关闭后会话应被清空，得到 %d", n)
	}
	obs.release()
}

func TestGroupInFlightDrainTimeout(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want time.Duration
	}{
		{0, defaultInFlightDrainTimeout},
		{-time.Second, 0},
		{time.Minute, time.Minute},
	}
	for _, c := range cases {
		g := new(Group)
		g.CloseTimeout = c.in
		if got := g.inFlightDrainTimeout(); got != c.want {
			t.Errorf("CloseTimeout=%v 时 inFlightDrainTimeout()=%v，期望 %v", c.in, got, c.want)
		}
	}
}

// 关闭后（关闸）请求直接 503，不再进入站点查找与资源访问。
func TestGroupCloseSealsRequests(t *testing.T) {
	g := NewGroup()
	if err := g.Close(); err == nil {
		t.Error("未 Start 就 Close，预期返回错误")
	}

	rec := httptest.NewRecorder()
	g.serveHTTP(rec, httptest.NewRequest("GET", "http://a.example/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("关闭后请求应返回 503，得到 %d", rec.Code)
	}
}

// Close 之后重新 Start：门禁必须重新打开（覆盖 drainGate 的代际重建）。
func TestGroupRestartAfterCloseReopensGate(t *testing.T) {
	g := NewGroup()
	if err := g.UpdateConfig(&config.Config{}); err != nil {
		t.Fatal(err)
	}

	waitRun := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if g.run.Load() == want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("等待 run=%v 超时", want)
	}

	firstDone := make(chan struct{})
	go func() {
		_ = g.Start()
		close(firstDone)
	}()
	waitRun(true)
	if err := g.Close(); err != nil {
		t.Errorf("第一次 Close: %v", err)
	}
	<-firstDone

	secondDone := make(chan struct{})
	go func() {
		_ = g.Start()
		close(secondDone)
	}()
	waitRun(true)

	rec := httptest.NewRecorder()
	g.serveHTTP(rec, httptest.NewRequest("GET", "http://unknown.example/", nil))
	if rec.Code == http.StatusServiceUnavailable {
		t.Error("重新 Start 后请求仍被门禁拒绝")
	}

	if err := g.Close(); err != nil {
		t.Errorf("第二次 Close: %v", err)
	}
	<-secondDone
}

// 并发请求与 Close 必须无数据竞争（配合 go test -race 运行）。
func TestGroupCloseConcurrentServeHTTP(t *testing.T) {
	g := NewGroup()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				g.serveHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://a.example/", nil))
			}
		}()
	}

	time.Sleep(20 * time.Millisecond)
	_ = g.Close()
	close(stop)
	wg.Wait()

	// 关闭后必须稳定返回 503（siteMan 已置 nil，读取路径不能再有竞争）
	rec := httptest.NewRecorder()
	g.serveHTTP(rec, httptest.NewRequest("GET", "http://a.example/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("关闭后请求应返回 503，得到 %d", rec.Code)
	}
}

func TestDrainGateSealAndWait(t *testing.T) {
	var (
		gate   drainGate
		sealed atomic.Bool
	)

	stale := gate.enter(&sealed)
	if stale == nil {
		t.Fatal("未关闸时 enter 应成功")
	}
	if gate.wait(-1) {
		t.Error("active>0 且 d<=0 时 wait 应返回 false")
	}

	gate.seal(&sealed)
	if gate.enter(&sealed) != nil {
		t.Fatal("seal 之后 enter 应返回 nil")
	}

	// 模拟“排空超时后重新 Start”：新一代计数不受上一代残留 handler 影响
	gate.reset()
	sealed.Store(false)
	cur := gate.enter(&sealed)
	if cur == nil {
		t.Fatal("reset 并解除关闸后 enter 应成功")
	}
	if gate.wait(10 * time.Millisecond) {
		t.Error("active>0 时 wait 应超时返回 false")
	}

	gate.leave(stale) // 上一代 handler 收尾
	if n := gate.len(); n != 1 {
		t.Errorf("旧代注销不应影响新代计数，当前=%d，期望 1", n)
	}

	gate.leave(cur)
	if !gate.wait(10 * time.Millisecond) {
		t.Error("归零后 wait 应返回 true")
	}
	if n := gate.len(); n != 0 {
		t.Errorf("归零后 len=%d，期望 0", n)
	}
}
