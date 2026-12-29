# 运行时：启动参数、`Group` 选项与关闭行为

本文说明 `cmd/main` 的命令行参数、`server.Group` 上与配置文件无关但影响行为的选项，
以及 `Group.Start` / `Group.Close` 的顺序语义。配置字段见 [config-servers.md](config-servers.md) / [config-sites.md](config-sites.md)。

---

## 1. 命令行参数（`cmd/main`）

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-RootDir` | 可执行文件所在目录 | 程序根目录。**启动时立刻 `os.Chdir` 到这里**，之后所有相对路径（`ConfigFile`、`LogFile`、`CertCache`、`AllowCertHost`、以及配置里的 `Directory.Root`、`TLS.RootCAs`、`CacheStaticFileDir` 等）都相对它。 |
| `-ConfigFile` | `config.json` | 主配置文件。相对路径会先 `Join(dir)` 成绝对路径再使用。 |
| `-LogFile` | `error.log` | 错误日志文件（追加写入），同时回显到 stdout；父目录不存在会自动创建。 |
| `-CertCache` | `ssl/auto` | 自动证书（Let's Encrypt）缓存目录。 |
| `-AllowCertHost` | `ssl/auto/host.txt` | 允许自动申请证书的域名白名单文件；每行一个域名，`#` 开头为注释。 |

**不带任何参数运行时只打印帮助并退出**（`flag.NFlag() == 0` → `flag.PrintDefaults()` 后 `return`）。
所以至少给一个参数，例如：

```bash
./vweb -RootDir=/opt/vweb -ConfigFile=config.json -LogFile=error.log
```

白名单文件热更新：`cmd/main` 也监听 `-AllowCertHost` 的 `Create|Write` 事件，改完即重新加载 `HostPolicy`。
文件为空或没有有效域名时报错并保留旧策略（首次加载失败 → 所有自动证书申请都会被拒绝，日志 `auto cert error`）。

### 1.1 退出信号

| 信号 | 行为 |
| --- | --- |
| `SIGINT` / `SIGTERM`（Windows 为 `os.Interrupt`） | 触发 `group.Close()` 优雅关闭；`Start` 返回后正常退出（退出码 0） |
| 关闭过程中**再次**收到信号 | 立即 `os.Exit(1)`（优雅关闭未完成，非零退出是正确语义） |
| `SIGQUIT` | **不拦截**：交给 Go 运行时打印 goroutine dump |
| `SIGHUP` / `SIGUSR1` / `SIGUSR2` | **不拦截**，按系统默认处置（SIGHUP 会直接终止进程） |

> 没有“发信号 reload”的语义；配置热更新靠文件监听（`fsnotify`）。
> 启动失败（`Group.Start` 返回错误）会 `closeGroup()` 后 `os.Exit(1)`。

### 1.2 自动证书

`cmd/main` 创建的 `autocert.Manager`：

- `Prompt: autocert.AcceptTOS`（接受 Let's Encrypt 协议）；
- `RenewBefore: 7 天`；
- `Cache: autocert.DirCache(-CertCache)`；
- `HostPolicy` 来自 `-AllowCertHost` 白名单（动态替换，支持热更新）。

`vweb.AutoCert(T.CertManager, srv.TLSConfig, routeHandler)` 在 `defaultServerConfig` 里被无条件调用，行为分三种：

| `CertManager` | `CS.TLS` | 效果 |
| --- | --- | --- |
| `nil` | 任意 | 直接返回原 handler，无任何影响（自建集成默认如此） |
| 非 `nil` | `nil`（明文监听） | `handler = CertManager.HTTPHandler(routeHandler)`：把 ACME HTTP-01 挑战从站点路由里摘出来由 autocert 应答 |
| 非 `nil` | 非空 | 在 `TLSConfig` 上安装 `GetCertificate`：**证书剩余寿命不足 3 天**时向 autocert 续期；同时自动把 `http/1.1` 与 `acme-tls/1` 补进 `NextProtos`（函数会 Clone 后再 append，不会改动配置） |

`cmd/main` 总是创建 `CertManager`（见 1.2 白名单约束）。也就是说：**TLS 证书不是“有手工证书就不用 autocert”** ——
`GetCertificate` 会被安装，并在证书快到期时尝试申请；`-AllowCertHost` 白名单里没有的域名会拿到
`auto cert error` 后回落到原证书。想要完全禁用自动申请，就在自建集成里不要设置 `Group.CertManager`。

---

## 2. `server.Group` 的运行时选项（Go API，不在配置文件里）

```go
group := server.NewGroup()
group.ErrorLog = log.New(os.Stderr, "", log.LstdFlags) // 默认输出 stdout
group.Module = dynamic.Module                          // 动态模板引擎路由（见 dynamic.md）
group.CertManager = &autocert.Manager{...}             // 可选
group.CloseTimeout = 30 * time.Second                  // 可选
group.UpdateConfig(&conf)
go func() { _ = group.Start() }()
```

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `ErrorLog` | `log.New(os.Stdout, "", LstdFlags\|Lshortfile)` | `Group` 的内部错误日志；也传给每个 `http.Server.ErrorLog` 与 `vweb.ServerHandlerDynamic.ErrorLog`。为 `nil` 时静默丢弃。 |
| `Module` | `nil`（**此时所有动态文件都解析失败**） | `func(name string) (vweb.DynamicTemplater, error)`，按**文件首行** `// 引擎名` 选择解释器。`cmd/main` 传的是 `dynamic.Module`。 |
| `CloseTimeout` | `0` = 5s（`defaultInFlightDrainTimeout`） | `Group.Close` 关闭监听后**等待在途请求（含 Hijack 的隧道/WebSocket）结束**的上限。`<0` = 不等待（立即释放站点资源，在途请求可能读到已释放的会话）。 |
| `CertManager` | `nil` | 见 1.2。 |
| `Version`（包变量） | `"Server/v3"` | 写入所有响应的 `Server` 头。 |

`Group` 还提供：`GetServer(laddr)`、`SiteMan()`、`SetServer(laddr, srv)`（自定义 `*http.Server` 级对象，SDK 用法）。

### 2.1 状态速查

| 调用 | 效果 |
| --- | --- |
| `UpdateConfig(conf)` | 先校验 `Connect`，再替换 `Group.config`；**未 `Start` 时只记录配置不生效** |
| `LoadConfigFile(path)` | 按主配置 `mtime` 判断是否变化 → `ParseFiles` → `UpdateConfig`；子配置变动不感知 |
| `Start()` | 启动（阻塞直到 `Close`）；已启动时返回错误；`Start` 失败会回收已绑定的监听并关闭 `exit` 通道 |
| `Close()` | 关闸 → 停监听 → 排空在途 → 释放站点资源；未运行时返回 `server: 服务组已经关闭！` |
| `SetServer(laddr, nil)` | 只删除登记，不关闭 server |

---

## 3. `Group.Start` / `Group.Close` 的顺序语义

### `Start`

1. 获取配置互斥锁；已 `run` 时返回错误。
2. 重置请求门禁（新一代）并初始化站点池/站点管理/路由（幂等）。
3. 标记 `run=true`；若有配置则执行一次 `updateConfigLocked`。
4. 失败 → `run=false`、关闭已启动监听、关闭 `exit` 并返回错误。
5. 阻塞等待 `exit` 关闭（由 `Close` 触发）。

### `Close`

| 步骤 | 行为 |
| --- | --- |
| 1 | 持锁：置 `closing=true`、`run=false`，取出并清空 `srvMan`，捕获 `sitePool` |
| 2 | 锁外：`reqGate.seal` 关闸 —— 此后新请求一律 `503 Service Unavailable` |
| 3 | 逐个停止监听：`ShutdownConn=true` 走 `http.Server.Shutdown`（`context.WithTimeout(30s)`，超时再 `Close`）；否则立即 `Close` |
| 4 | 排空在途请求，最多 `CloseTimeout`（默认 5s）；超时打印告警并继续 |
| 5 | 释放站点池：遍历所有站点 → 关闭代理集合/插件/动态模板缓存 → 异步执行每条会话的 `Defer`（最多等 3s）→ `sitePool.Close()` |
| 6 | 回收 Group 级默认代理集合（`Sites.Public.Proxy` 构建的那份） |
| 7 | 清空 `sitePool`、`siteMan`、关闭 `exit` |

> 在途请求感知范围：`serveHTTP` 入口共用的 `reqGate`，因此 **CONNECT 隧道、WebSocket、`tcp://` 转发都算在途**，
> 而 `http.Server.Shutdown` 对这些 Hijack 后的连接是不等待的 —— 所以真正“等”的是 `CloseTimeout` 这一段。
> 热重载（`UpdateConfig`）**不会**关闭 `Group` 的请求门禁，只是在站点层面替换快照/转发表/代理集合。

---

## 4. 与关闭/重载相关的配置字段

| 配置字段 | 作用阶段 | 说明 |
| --- | --- | --- |
| `Servers.Listen[*].CS.ShutdownConn` | 关闭 / 重载单监听 | `true` 走 `Shutdown`（等请求，最长 30s）；`false` 立即 `Close` |
| `Group.CloseTimeout` | `Group.Close` | 等 Hijack 长连接收尾的上限 |
| `Session.Defer`（Go API） | 会话过期/删除/关闭 | 异步执行的特有上限 3s（`sessionFreeWaitTimeout`），超时打印 `server: 等待会话 Defer 超过 3s，放弃等待` |
| `SiteProxy.*Timeout` | 隧道活跃期间 | 隧道/升级连接空闲超时（`DataTimeout`）与半关闭收尾（`HalfCloseTimeout`） |

---

## 5. 自建集成的最小骨架

```go
conf := new(config.Config)
if err := conf.ParseFiles("config.json"); err != nil { /* 处理 */ }

g := server.NewGroup()
g.Module = dynamic.Module // 需要动态模板时
if err := g.UpdateConfig(conf); err != nil { /* 处理 */ }

go func() { _ = g.Start() }() // 阻塞至 Close
defer g.Close()               // 优雅关闭
```

> `UpdateConfig` 之后可以继续调用 `LoadConfigFile`（按 mtime），也可以在自己收到文件事件时重新 `ParseFiles` + `UpdateConfig`，
> 行为与 `cmd/main` 一致。
