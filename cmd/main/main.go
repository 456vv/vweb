package main

import (
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/456vv/vweb/v3/acme/autocert"
	"github.com/456vv/vweb/v3/cmd/main/internal/dynamic"
	"github.com/456vv/vweb/v3/server"
	"github.com/456vv/vweb/v3/server/config"
	"github.com/456vv/x/watch"
	"github.com/fsnotify/fsnotify"
)

var version = "App/v2.0"

var (
	fRootDir       = flag.String("RootDir", filepath.Dir(os.Args[0]), "程序根目录")
	fConfigFile    = flag.String("ConfigFile", "config.json", "配置文件")
	fLogFile       = flag.String("LogFile", "error.log", "日志文件地址")
	fCertCache     = flag.String("CertCache", "ssl/auto", "证书缓存目录")
	fAllowCertHost = flag.String("AllowCertHost", "ssl/auto/host.txt", "允许自动申请证书文件路径")
)

func main() {
	nlog := log.New(os.Stdout, "", log.LstdFlags)
	nlog.Printf("程序版本：%s | %s\n", server.Version, version)

	// 文件行参数
	flag.Parse()
	if flag.NFlag() == 0 {
		flag.PrintDefaults()
		return
	}

	var err error

	// 程序根目录
	if err = os.Chdir(*fRootDir); err != nil {
		panic(err)
	}
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	nlog.Printf("根目录：%s\n", dir)

	// 配置文件绝对地址
	if !filepath.IsAbs(*fConfigFile) {
		*fConfigFile = filepath.Join(dir, *fConfigFile)
	}

	// 日志文件对象
	if logDir := filepath.Dir(*fLogFile); logDir != "" && logDir != "." {
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			panic(err)
		}
	}
	logFile, err := os.OpenFile(*fLogFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		nlog.Println(err)
		return
	}
	defer logFile.Close()
	log.SetFlags(log.LstdFlags | log.Lshortfile)
	log.SetOutput(io.MultiWriter(logFile, os.Stdout))

	// 局部变量：通过闭包共享给 HostPolicy 与热重载逻辑
	var hostPolicy atomic.Pointer[autocert.HostPolicy]
	// 服务器
	group := server.NewGroup()
	group.ErrorLog.SetOutput(logFile)
	group.Module = dynamic.Module
	group.CertManager = &autocert.Manager{
		Prompt:      autocert.AcceptTOS,
		RenewBefore: time.Hour * 7 * 24, // 7天
		Cache:       autocert.DirCache(*fCertCache),
		HostPolicy:  newDynamicHostPolicy(&hostPolicy),
	}

	var closeOnce sync.Once
	closeGroup := func() {
		closeOnce.Do(func() {
			if err := group.Close(); err != nil {
				nlog.Printf("关闭服务组出现错误：%v\n", err)
			}
		})
	}
	defer closeGroup()

	// 加载自动证书允许文件
	if err := loadAutoCertHostPolicy(&hostPolicy, *fAllowCertHost); err != nil {
		nlog.Printf("加载自动证书允许文件失败：%v\n", err)
	}

	// 文件看守
	watcher, err := watch.NewWatch()
	if err != nil {
		nlog.Println(err)
		return
	}
	defer watcher.Close()

	// 加载配置文件，支持子配置文件。
	var reloadMu sync.Mutex
	updateConfig := func(filePath string) {
		reloadMu.Lock()
		defer reloadMu.Unlock()

		var next config.Config
		// 始终从主配置重建全部子配置，子配置删除后不会残留在旧对象中。
		if err := next.ParseFiles(*fConfigFile); err != nil {
			nlog.Printf("加载配置文件出现错误: %s\n", err)
			return
		}
		if err := group.UpdateConfig(&next); err != nil {
			nlog.Printf("更新配置出现错误: %s\n", err)
			return
		}
		nlog.Printf("加载配置文件成功: %s\n", filePath)
	}
	updateConfig(*fConfigFile)

	if err := watcher.Monitor(filepath.Dir(*fConfigFile), func(e fsnotify.Event) {
		// fsnotify.Op 是位掩码，Write|Chmod 等组合值不是独立 case。
		if e.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) == 0 {
			return
		}
		name := filepath.Base(e.Name)
		// 只接受主配置和子配置。目录中无关 JSON/YAML 不能触发覆盖。
		if name != filepath.Base(*fConfigFile) && !watchedSubConfig(name) {
			return
		}
		updateConfig(e.Name)
	}); err != nil {
		nlog.Printf("监视配置目录出现错误：%v\n", err)
	}

	if err := watcher.Monitor(filepath.Clean(*fAllowCertHost), func(event fsnotify.Event) {
		// 修改原因：与配置监视相同，按位判断实际发生的事件。
		// 这不解决 HostPolicy 字段本身的并发替换问题。
		if event.Op&(fsnotify.Create|fsnotify.Write) == 0 {
			return
		}
		if err := loadAutoCertHostPolicy(&hostPolicy, event.Name); err != nil {
			nlog.Printf("重新加载自动证书允许文件失败：%v\n", err)
		}
	}); err != nil {
		nlog.Printf("监视证书白名单出现错误：%v\n", err)
	}

	// 信号处理：main 包自己持有信号通道，不再依赖 base.Interrupted。
	//
	// 放弃 base.Interrupted 的原因：它是“关闭型” channel（close 之后永远可读），
	// 无法区分第一次与第二次信号——第二次 <-Interrupted 立即返回，使
	// “再次收到信号强制结束”分支变成“优雅关闭刚结束就 os.Exit(1)”，
	// 既让正常停机上报失败退出码，又跳过了 main 的 defer。
	//
	// 同时不再调用 base.StartSigHandlers()：它把 SIGQUIT/SIGHUP/SIGUSR1/SIGUSR2
	// 也当作退出信号，会吞掉 kill -QUIT 的 goroutine dump（见 VW-22）。
	// 未注册的 SIGHUP 恢复默认处置（立即终止），需要 reload 语义时另行设计。
	//
	// 缓冲 4：优雅关闭期间收到的信号排队而不是被 os/signal 丢弃，
	// 保证任何时刻都有读者能取到“第二次信号”。
	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, termSignals()...)
	defer signal.Stop(sigCh)

	// Group.Start 在 Group.Close 关闭内部 exit 通道后才返回，用独立 goroutine 承载。
	startErr := make(chan error, 1)
	go func() { startErr <- group.Start() }()

	var first os.Signal
	select {
	case err = <-startErr:
		// 启动失败必须非零退出，否则 systemd Restart=on-failure 不会重启。
		nlog.Printf("启动失败：%s\n", err)
		// 释放可能已绑定的端口与站点池；服务组已关闭时只会多打一行日志。
		closeGroup()
		os.Exit(1)
	case first = <-sigCh:
	}

	nlog.Printf("收到退出信号 %v，正在优雅关闭...\n", first)

	closed := make(chan struct{})
	go func() {
		closeGroup()
		close(closed)
	}()

	select {
	case <-closed:
		// 等 Start 归位，让退出码只由 main 的返回决定，
		// 避免 os.Exit 与 main return 之间的竞态。
		if err := <-startErr; err != nil {
			nlog.Printf("服务组退出：%v\n", err)
		}
		nlog.Println("优雅关闭完成")
		// 正常路径不调用 os.Exit：main 返回 → 退出码 0 → defer 链完整执行。
	case sig := <-sigCh:
		// 强杀意味着优雅关闭未完成，非零退出是正确语义。
		nlog.Printf("再次收到信号 %v，强制结束\n", sig)
		os.Exit(1)
	}
}
