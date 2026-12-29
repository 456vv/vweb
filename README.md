# vweb

一个用 Go 编写的高性能、模块化、可扩展的 Web 服务器框架。内置多站点托管、动态模板执行、插件化 RPC/HTTP 通信、配置热重载、Let's Encrypt 自动证书、会话管理、URL 重写、静态文件服务、反向代理与 CONNECT 隧道网关，并提供一套安全的反射函数库（`builtin`）供动态模板与脚本层调用。

---

## 文档入口

| 文档 | 内容 |
| --- | --- |
| **[docs/readme.md](docs/readme.md)** | 文档索引 + **单位/默认值速查**（时间字段单位不统一，先看这里） |
| [docs/configuration.md](docs/configuration.md) | 配置加载、子配置、公共模板引用与合并、热重载、校验粒度、**废弃字段表**、**常见坑清单** |
| [docs/config-servers.md](docs/config-servers.md) | `Servers` 逐字段参考（`CC` / `CS` / `TLS` / `Listen`） |
| [docs/config-sites.md](docs/config-sites.md) | `Sites` 逐字段参考（站点 / `Forward` / `Proxy` / `Plugin` / `Dynamic` / `Header` / `Session` / `Connect`） |
| [docs/dynamic.md](docs/dynamic.md) | 动态模板：后缀与引擎、文件首行约定、两级缓存、静态化与 `Dot.SaveStatic` |
| [docs/runtime.md](docs/runtime.md) | 启动参数、`Group` 运行时选项、自动证书、`Start`/`Close` 顺序与信号语义 |
| [docs/config-json.md](docs/config-json.md) · [docs/config-yaml.md](docs/config-yaml.md) · [docs/config-toml.md](docs/config-toml.md) | 三种格式的完整示例 |

---

## 特性

- **多站点托管**：一个进程管理多个站点，按 `Host` 隔离；支持按标签的通配符域名（`*.example.com`、`*.*.example.com`、`*` —— `*` 只顶一个标签，且端口按字面匹配）
- **多监听地址**：配置即可同时启动任意数量的 `IP:Port` 监听；连接参数、服务器参数、TLS 可独立配置并热重载。
- **动态模板执行**：按文件后缀路由到不同引擎（`yaegi`、`yaegi2`、`igop`、`template`、`wasm`）；支持模板缓存（`Cache`、`CacheParseTimeout`）与静态化落盘（`CacheStaticFileDir`、`CacheStaticTimeout` + `Dot.SaveStatic`）。
- **路由能力**：精确匹配（`O(1)`）、正则（`^`/`$` 界定）、通配符（`[]*?\`）、占位符（`/user/{id}`、`b{id}b`）、按 HTTP 方法分组；三种注册方式 `Func` / `Dot` / `Handle`。
- **反向代理 / URL 重写**：规则在配置加载期预编译；支持重定向（`RedirectCode`）、排除路径、连续匹配（`End`）、HTTP/1.1·HTTP/2·h2c·HTTP/3 上游、隧道（`tcp://`）。
- **CONNECT 隧道网关**：把本服务当 HTTP 代理出口，`Allow`/`Deny` 白名单在**加载期**校验，空白名单 = 全部拒绝。
- **插件系统**：
  - `PluginRPC`：基于 `net/rpc` + `ugorji/go/codec`（MessagePack）的连接池 RPC 客户端
  - `PluginHTTP`：基于 `http.Transport` 的反向代理 / 网关客户端
  - `plugin` 包同时提供 `ServerRPC` 与 `ServerHTTP`，可独立部署为 RPC/HTTP 后端
- **会话管理**：可配置 Cookie 名称、ID 长度、空闲过期、加盐；`Defer` 退出回调、`InstantDeadAll` 批量清理、并发受限的 Defer 执行。
- **全局缓存与会话**：基于 `vmap`，支持键级过期、过期回调、遍历、重置。
- **静态文件服务**：`GET/HEAD`、`Range`（单/多区间、后缀区间）、`ETag`、`If-None-Match`、`If-Range`、`Cache-Control`、`Last-Modified`、`multipart/byteranges`；拒绝 FIFO/设备等非普通文件。
- **HTTPS / TLS**：多证书、`ClientCAs` 双向认证（自动提升为 `RequireAndVerifyClientCert`）、密码套件自动填充、版本约束、`NextProtos`、`autocert` 自动申请证书。
- **Let's Encrypt 自动证书**：`host.txt` 白名单动态热重载，白名单为空时默认拒绝自动申请。
- **配置热重载**：主配置及子配置变更后重建站点、服务器与插件；支持 `config.json` / `config.toml` / `config.yaml` 及 `*.site.*`、`*.listen.*` 子配置；配置未变的监听不会断连。
- **优雅关闭**：`Group.Close` 先关闸、再停监听、再排空在途请求（含 `hijack` 长连接，上限 `Group.CloseTimeout`），最后才释放会话/模板/代理；`ShutdownConn=true` 时走 `http.Server.Shutdown`。
- **健壮性**：路径穿越与符号链接逃逸防护、临时文件原子提交、动态模板引用计数、并发安全 `map` 快照、BOM 兼容、`Range` 段数上限、反射解包层数上限。
- **内置函数库**：`builtin` 包提供 `Get` / `Set` / `Make` / `Compute` / `Len` / `Append` / `Copy` / `Convert` / `Init` / `CopyStruct` / `CopyStructDeep` / `GetSlice` / `SetSlice` / `DepthField` 等。

---

## 快速开始

### 环境要求

- **Go 1.27+**（`go.mod` 已声明 `go 1.27.0`）。
  代码使用了 `errors.AsType`、`sync.WaitGroup.Go`、`strings.SplitSeq`、`http.Protocols` 等较新的标准库 API，低版本无法编译。

### 编译

```bash
git clone https://github.com/456vv/vweb.git
cd vweb
go build -o vweb ./cmd/main
```

**构建标签**（不指定时 `cmd/main/internal/dynamic` 里没有任何引擎，动态页会报 “does not support dynamic parsing”）：

| 标签 | 注册的引擎名 |
| --- | --- |
| `dynamic_yaegi` | `yaegi` |
| `dynamic_yaegi2` | `yaegi2`（需同时加 `yaegi_lib`） |
| `dynamic_igop` | `igop`（Ixgo/Igop） |
| `dynamic_template` | `template`（`text/template` 风格） |
| `dynamic_wazero` | `wasm`（wazero） |
| `dynamic_wazy` | `wasm`（wazy，WASI Preview2） |
| `general` | 以上全部（注意两个 `wasm` 实现会互相覆盖，发布请用具体标签） |

仓库自带的 `cmd/main/all_build_*.bat` 使用：

```
-tags=yaegi_lib,dynamic_yaegi,dynamic_yaegi2,dynamic_wazy,dynamic_template
```

### 运行

```bash
./vweb -RootDir=/opt/vweb -ConfigFile=config.json -LogFile=error.log
```

**启动参数**

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-RootDir` | 程序所在目录 | 程序根目录（启动时 `chdir`） |
| `-ConfigFile` | `config.json` | 主配置路径，支持 `.json` / `.toml` / `.yaml` / `.yml` |
| `-LogFile` | `error.log` | 日志文件（同时输出到 stdout） |
| `-CertCache` | `ssl/auto` | Let's Encrypt 证书缓存目录 |
| `-AllowCertHost` | `ssl/auto/host.txt` | 自动申请证书的域名白名单（每行一个，`#` 注释） |

> **不带任何 flag 时会打印帮助后退出**（`flag.NFlag() == 0`）。

信号处理：仅 `SIGINT` / `SIGTERM`（Windows 上是 `os.Interrupt`，已涵盖 Ctrl+C / 关闭窗口等事件）触发优雅关闭；关闭期间再收到一次信号则 `os.Exit(1)` 强制结束。
`SIGQUIT` 刻意**不**注册——留给 Go 运行时打印 goroutine dump；`SIGHUP`/`SIGUSR1`/`SIGUSR2` 保持默认处置。
（`cmd/main` 也不再使用 `cmd/main/internal/base.StartSigHandlers`，因为它会把 `SIGQUIT`/`SIGHUP` 当退出信号，吞掉 `kill -QUIT` 的栈信息。）

---

## 项目结构

```
vweb/
├── acme/                      # ACME (RFC 8555) 客户端
│   ├── acme.go                # 账户/订单/授权 API
│   ├── rfc8555.go             # 协议实现
│   ├── jws.go                 # JWS 签名
│   ├── http.go                # HTTP-01 / TLS-ALPN-01 挑战
│   └── autocert/              # 自动证书管理（热更新、续期、缓存）
├── builtin/                   # 动态模板内置函数库
│   ├── boolean.go             # And/Or/Not/EQ/LT/GT/…
│   ├── builtin.go             # Get/Set/Make/Init/CopyStruct/DepthField…
│   ├── chan.go                # Send/Recv/TrySend/TryRecv/Close
│   ├── number.go              # Compute（动态算术）
│   └── types.go               # 类型解析、转换、指针初始化（maxIndirect=64）
├── cmd/main/                  # 可执行入口
│   ├── internal/base/         # 可选：跨平台信号处理助手（main 未使用）
│   ├── internal/dynamic/      # 动态引擎注册表（default.go + 各引擎，构建标签控制）
│   ├── func.go                # 自动证书白名单加载、子配置后缀识别
│   ├── main.go                # 主入口（flag、watch、优雅关闭）
│   ├── signal_unix.go / signal_other.go   # 退出信号集合（SIGINT/SIGTERM）
│   └── all_build_*.bat        # 交叉编译脚本（含 -tags）
├── docs/                      # 使用文档（配置总纲 + 字段参考 + 三种格式示例）
├── internal/symlink/          # 符号链接解析（fs.go / fs_unix.go / fs_windows.go，兼容 junction）
├── plugin/                    # 可独立部署的 RPC/HTTP 服务器
│   ├── ServerHTTP.go          # http.Server 封装（TLS/keepalive）
│   ├── ServerRPC.go           # codec 版 RPC 服务器（CONNECT + debug 页）
│   └── tcpKeepAliveListener.go
├── proxy/                     # 反向代理核心
│   └── http.go                # NewRequest/WriteResponse/HostMode/ProxyStatus/逐跳头
├── server/                    # 服务组、监听器、配置解析
│   ├── config/
│   │   ├── Config.go          # 配置结构、公共模板合并、Connect 规则校验
│   │   ├── proxy.go           # 按配置构造 Transport（http1/2、h2c、http3）
│   │   └── test/              # 历史配置样例（字段可能已过期，以 docs/ 为准）
│   ├── Server.go              # Server + Group：路由分发、热重载、优雅关闭
│   ├── listener.go            # TCP 选项 + 可选 TLS 包装
│   ├── proxy.go               # proxySet/proxyClient：forward/upgrade/tunnel
│   ├── tunnel.go              # 隧道拨号器（直连 / HTTP CONNECT / SOCKS5）
│   ├── plugin.go              # 插件客户端管理
│   └── func.go                # 贬域名匹配、Header、路径安全
├── test/                      # 手工联调用的配置与 wwwroot
├── Cookie.go                  # Cookie 工具
├── Global.go                  # 站点全局数据接口（Globaler）
├── Session.go                 # 单个会话（Sessioner）
├── Sessions.go                # 会话集（Sessions：ID 生成、Cookie、回收）
├── Site.go                    # Site / SitePool / SiteMan
├── Response.go                # Response 封装（Responser）
├── PluginHTTP.go              # HTTP 插件客户端
├── PluginRPC.go               # RPC 插件客户端（codec + 连接池）
├── plugin.go                  # 插件类型定义
├── defer.go                   # 延迟调用（ExitCall）
├── dot.go                     # Dot 上下文（模板点）与 SaveStatic
├── func.go                    # PagePath、AutoCert、随机 ID 等
├── path_safety.go             # 页面路径解析与符号链接约束
├── reflect.go                 # 反射调试输出
├── rewrite.go                 # URL 重写（Forward.Compile / Rewrite）
├── route.go                   # 路由系统
├── serverHandlerDynamic.go    # 动态模板处理（引用计数、缓存、引擎选择）
├── serverHandlerStatic.go     # 静态文件处理（两阶段、Range、ETag）
└── vweb.go                    # 上下文 key 与常量
```

> 文件名大小写以 git 仓库为准（Windows 文件系统不区分大小写，Linux 上区分）。

---

## 配置文件

完整字段说明在 [docs/config-sites.md](docs/config-sites.md) / [docs/config-servers.md](docs/config-servers.md)，这里只给一个能跑的最小样板：

```jsonc
{
  "Servers": {
    "Listen": {
      ":8080": { "Status": true },                       // 明文
      ":8443": {
        "Status": true,
        "CS": {
          "ShutdownConn": true,
          "ReadHeaderTimeout": 10000,
          "TLS": {
            "RootCAs": [{ "CertFile": "ssl/a.crt", "KeyFile": "ssl/a.key" }],
            "NextProtos": ["h2", "http/1.1"],
            "MinVersion": 771,                             // TLS 1.2
            "MaxVersion": 772                              // TLS 1.3
          }
        }
      }
    }
  },
  "Sites": {
    "Public": {
      "Proxy": {
        "default": { "Protocols": ["http1", "http2"], "MaxIdleConnsPerHost": 32 }
      }
    },
    "Site": [
      {
        "Status": true,
        "Name": "示例站点",
        "Identity": "example",                             // 必填且唯一
        "Host": ["example.com", "127.0.0.1:8080"],          // 非 80/443 要带端口
        "Directory": { "Root": "wwwroot" },
        "IndexFile": ["index.html", "index.go"],
        "Dynamic": { "Ext": [".go"], "Cache": true, "CacheParseTimeout": 60 },
        "Proxy": {
          "backend": { "PublicName": "default", "Addr": "127.0.0.1:8081", "XForwardedEnable": true }
        },
        "Forward": {
          "127.0.0.1:8080": {
            "List": [
              {
                "Status": true,
                "Path": ["^/api/(.*)$"],
                "RePath": "http://127.0.0.1:8081/$1",
                "End": true,
                "Proxy": "backend"
              }
            ]
          }
        },
        "Session": { "Name": "VID", "Expired": 1200 },     // 秒
        "Header": { "MIME": { ".wasm": "application/wasm" } },
        "ErrorPage": { "404": "404.html", "502": "502.html" }
      }
    ]
  }
}
```

### 单位提醒（最常踩的坑）

| 结构体 | 单位 |
| --- | --- |
| `Servers.Public.CC`（`Conn`）、`CS`（`Server`） | **毫秒**（`Conn.Linger` 是**秒**） |
| `SitePlugin`、`SiteProxy` 的所有超时 | **毫秒** |
| `SiteSession.Expired`、`SiteDynamic.CacheParseTimeout/CacheStaticTimeout`、`SiteHeaderType.PageExpired` | **秒** |
| `MaxHeaderBytes`、`MaxBodySize`、`MaxResponseHeaderBytes`、`*Buffer` | **字节** |

`0` 大多表示“用库/系统默认值”，不是“不限”。逐字段的默认值见 [docs/config-servers.md](docs/config-servers.md) 与 [docs/config-sites.md](docs/config-sites.md)。

> **`Status` 默认是 `false`**：`Listen`、`Site`、`SitePlugin`、`SiteForward`、`SiteConnect` 都必须显式写 `true`。

### 子配置文件

主配置所在目录下的以下文件会被 `Config.ParseFiles` 自动加载（不递归）：

| 文件 | 顶层结构 | 合并方式 |
| --- | --- | --- |
| `*.site.json` / `*.site.yaml` / `*.site.yml` | `[]Site` | 按 `Identity`：同名替换、异名追加 |
| `*.site.toml` | `[[Site]]`（TOML 无法表达顶层数组） | 同上 |
| `*.listen.json` / `*.listen.toml` / `*.listen.yaml` / `*.listen.yml` | `map[string]Listen` | 同名覆盖 |

```toml
# example.site.toml
[[Site]]
Status = true
Identity = "example"     # 与主配置同名 → 整条替换
Host = ["example.com"]
IndexFile = ["index.html"]

[Site.Directory]
Root = "wwwroot"
```

> `ParseFiles` 是**事务性**的：主配置 + 全部子配置要么一起生效，要么整份不生效（失败时保留旧配置）。
> 未知字段在 `ParseFiles` 路径下**静默忽略**，字段名拼错不会报错——请与文档逐字核对。

---

## 路由

`vweb.Route` 实现 `http.Handler`，可直接交给 `http.Server`。三种注册方式：

- `Func(url, func(http.ResponseWriter, *http.Request))` —— 标准处理函数
- `Dot(url, func(vweb.Doter))` —— 可注册多个，按顺序执行，写响应后停止
- `Handle(url, http.Handler)` —— 任意标准 `http.Handler`

```go
route := new(vweb.Route)

// 未匹配到任何路由时的兜底；不设置则返回 404
route.HandlerDefault = func(w http.ResponseWriter, r *http.Request) {
    http.Error(w, "not found", http.StatusNotFound)
}

route.Func("/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })   // 精确（O(1)）
route.Func(`^/api/v\d+/`, apiHandler)                                                           // 正则
route.Func("/static/*", staticHandler)                                                          // 通配符（* 不跨 /）
route.Dot("/user/{id}", func(d vweb.Doter) {                                                    // 占位符
    params, _ := d.Context().Value(vweb.URLParamsContextKey).(map[string]string)
    d.Response().WriteString("id=" + params["id"])
})
route.Handle("/upload", http.MaxBytesHandler(uploadHandler, 1<<20))
```

### 按 HTTP 方法分组

```go
route.Method(http.MethodGet).Func("/user/{id}", getUser)
route.Method(http.MethodPost).Func("/user", createUser)
route.Method("*").Func("/legacy", legacyHandler)   // ""、"*"、"ANY" 等价于不限定方法
```

匹配顺序（`Route.ServeHTTP`）：

1. 请求方法对应的路由表：精确 → 正则/通配符/占位符（按注册顺序）
2. `HEAD` 未注册时回落 `GET` 表
3. global 表（`Func`/`Dot`/`Handle` 直接注册的路由）
4. `HandlerDefault`；未设置则 404（带 `Connection: close`）

删除注册：处理函数传 `nil`（作用域与注册一致）。

```go
route.Func("/health", nil)                   // 删除 global 的 /health
route.Method("GET").Func("/user/{id}", nil)  // 只删 GET
```

占位符规则：`{name}` 匹配非空值；`b{id}b` 支持前后缀；不允许相邻占位符 `{a}{b}`；结果以 `map[string]string` 存进 `vweb.URLParamsContextKey`。

> 设置 `SetSiteMan` 后，`ServeHTTP` 会先按 `Host` 选站，并把 `*Site`、`Router` 放进 `SiteContextKey`、`RouterContextKey`。
> **找不到 Host 会直接 Hijack 并断开连接**（不返回 404），所以站点 `Host` 必须包含客户端实际请求的域名（含端口）。

---

## 插件系统

### RPC 插件（`PluginRPC`）

服务端与客户端都使用 **`ugorji/go/codec`** 的 MessagePack（非 `gob`）。`Register` 是空实现；编解码可用 `MsgpackHandle` 的 `MapType`/`SetExt` 调整。

```go
c := &vweb.PluginRPCClient{
    ConnPool: vconnpool.NewPool(),
    Addr:     "127.0.0.1:9001",
    Path:     "/_goRPC_",        // 默认值
}
rpc, err := c.Connection()
if err != nil { /* ... */ }
defer rpc.Close()                // 回池；失败场景用 Discard

var reply string
err = rpc.Call("Example.Hello", "world", &reply)
```

服务端：

```go
srv := plugin.NewServerRPC()
srv.RegisterName("Example", new(ExampleService))
srv.HandleHTTP("/_rpc", "/_rpc/debug")   // HTTP CONNECT 隧道 + 只读 debug 页
srv.Addr = ":9001"
srv.ListenAndServe()
```

### HTTP 插件（`PluginHTTP`）

```go
c := &vweb.PluginHTTPClient{
    Tr:     &http.Transport{},
    Addr:   "127.0.0.1:9000",   // 注意：host:port，不是 URL
    Scheme: "http",
    Host:   "backend",
}
p, _ := c.Connection()
// p 实现 http.Handler
http.ListenAndServe(":8080", p)
```

> `Addr` 非空且 `Tr.Proxy == nil` 时会**定向拨号**到该地址；`Addr` 为空则用请求自身的 Host。
> `pluginHTTP` 会剥离逐跳标头，`RoundTrip` 使用请求自身的 context。

### 上游代理（`Proxy`）

`Forward` 把路径重写成 `http(s)://` 绝对 URL 时，请求会被反向代理到该上游；重写成 `tcp://host:port` 时走裸 TCP 隧道。

代理配置分三层组织：

| 层 | 作用 |
| --- | --- |
| `Sites.Public.Proxy[name]` | 公共模板库，可被多个站点继承 |
| `Site.Proxy[name]` | 站点自己的出口（连接池）；字段非零值覆盖同名公共模板，`PublicName` 指定继承哪个 |
| `Forward.List[].Proxy` | 规则层按名字引用站点条目（空 = 内置零配置出口） |

> 注意：`Sites.Public.Proxy` **不会**自动成为站点出口，必须由 `Site.Proxy[name].PublicName` 显式继承。

| 配置 | 说明 |
| --- | --- |
| `Protocols` | 空 = `http1`+`http2`；可选 `http1` / `http2` / `h2c`（明文 HTTP/2，**必须独占一个代理**）/ `http3`（QUIC，需 https 上游，**也必须独占**） |
| `Addr` | 固定拨号地址（`host:port`），非空且无 `ProxyURL` 时所有请求都拨到它 |
| `Host` | 固定上游主机（覆盖 `RePath` 的 host，含端口） |
| `Scheme` | 覆盖目标协议（`https` + `Addr` 常用于“内网明文拨号 + TLS 到上游”） |
| `HostMode` | `target`（默认，Host 头用上游）/ `preserve`（透传客户端 Host） |
| `XForwardedEnable` | **默认 `false`**：不补 `X-Forwarded-For/Proto/Host`；`true` 时追加（不覆盖） |
| `ErrorPageEnabled` | **默认 `false`**：失败回纯文本；`true` 才用站点 `ErrorPage` |
| `MaxBodySize` | 请求体上限（字节），`0` = 不限；超限返回 413 |
| `DataTimeout` / `HalfCloseTimeout` | 隧道与 `101` 升级（WebSocket）的空闲超时 / 半关闭收尾窗口（毫秒） |
| 传输层字段 | 与 `SitePlugin` 的 HTTP 段一致（`ProxyURL`、`TLS`、超时、连接数、`ForceAttemptHTTP2` 等）；以 `http.DefaultTransport` 为底，**零值等于 Go 默认值**，不会出现“无超时、不走环境代理” |

> 出口名字：`Proxy: ""` 用**内置零配置出口**（DefaultTransport 克隆 + 环境代理）；写了不存在的名字**不会回落到 `default`**，规则直接无法转发（日志 + 502）。
> `Upgrade` 请求在响应 `101` 时自动 Hijack 双向透传；`Trailer` 会透传（gRPC 依赖）。
> 热重载替换代理时，旧 Transport 只回收空闲连接，在途请求不受影响。

### CONNECT 隧道网关

```json
{
  "Sites": {
    "Public": {
      "Proxy": { "exit": { "ProxyURL": "http://user:pass@10.0.0.1:3128" } },
      "Connect": [{
        "Status": true,
        "Proxy": "exit",
        "Allow": ["*:443", "*.example.com", "10.0.0.0/8"],
        "Deny": ["169.254.169.254:80"],
        "ClientAllow": ["10.0.0.0/8", "192.168.*.*"],
        "ClientDeny": ["10.1.2.3"],
        "ClientIPHeader": ["CF-Connecting-IP"]
      }]
    }
  }
}
```

- `Proxy` 必须**显式**指向 `Sites.Public.Proxy` 中已存在的名字（不提供隐式默认出口，避免绕过白名单）。
- `Allow` 为空 = **全部拒绝**；`Deny` 优先于 `Allow`。
- `ClientAllow/ClientDeny` 是**客户端来源**规则（谁能来连），与 `Allow/Deny`（能去哪里）两条链独立；
  与目标白名单相反，`ClientAllow` 为空 = **不限制**。
- 客户端规则支持 `*`、裸 IP、CIDR（`10.0.0.0/8`）、掩码（`10.0.0.0/255.0.0.0`）、
  通配符（`192.168.*.*`）、区间（`10.0.0.1-10.0.0.50`），加载期校验。
- `ClientIPHeader` 仅在本服务前面有**可信代理**（会覆盖该头）时配置，否则客户端可伪造绕过规则。
- 规则语法在**加载期**校验，非法规则导致整份配置被拒绝（避免 `Deny` 的 typo 变成 fail-open）。
- **通配子域不能带端口**：`*.example.com` ✅；`*.example.com:443` ❌（整份配置被拒）。
- `CONNECT` 的 Host 是隧道目标而非 vhost，所以只能配置在公共层（无法按站点区分）。

---

## 动态模板

`ServerHandlerDynamic` 依据文件头选择引擎：

- WASM 二进制（魔数 `\0asm`）→ 引擎 `wasm`
- 否则**第一行必须是** `// <引擎名>` 注释（UTF-8 BOM 会被跳过），例如 `// yaegi`、`// igop`、`// template`
- 引擎名由 `cmd/main/internal/dynamic` 的构建标签注册（见「构建标签」）

```go
// yaegi
package main

import "github.com/456vv/vweb/v3"

func Main(d vweb.Doter) {
    d.Response().WriteString("Hello, " + d.Request().URL.Path)
}
```

入口函数名由文件路径推导（`entryname`）：

| 文件名 | 入口 |
| --- | --- |
| `index.go` | `Main` |
| `about.go` | `About`（首字母大写） |
| `foo-bar.go`、`1x.go`、无扩展名 | `Main`（含非字母数字字符或数字开头时统一用 `Main`） |

缓存与静态化：

- `Dynamic.Cache: true` 缓存**已解析的模板执行器**（不是输出）；`CacheParseTimeout`（秒）到点 `Close`，`0` = 永不过期。
- `Dynamic.CacheStaticFileDir` 开启静态化后，`Dot.SaveStatic(path)` 把渲染结果落盘，后续请求直接命中静态文件（优先于转发规则）。
- 引用计数（`refCountedTemplater`）保证并发 `Execute` 与 `Close` 不冲突：热重载替换处理器时，在途请求仍能完成，底层引擎只 `Close` 一次。

---

## 会话与缓存

```go
// 在 Dot 中访问
s := d.Session()          // Sessioner
s.Set("uid", 42)
uid := s.Get("uid")
s.SetExpired("token", 5*time.Minute)
s.SetExpiredCall("token", 5*time.Minute, func(v any) { log.Println("expired:", v) })
s.Defer(func() { log.Println("session destroyed") })

g := d.Global()           // Globaler
g.Set("site_version", "v1")
```

`Sessions` 负责 ID 生成（`crypto/rand` + 可选 `Salt`）、Cookie 写入（`HttpOnly`、`SameSite=Lax`、HTTPS 下自动 `Secure`）、后台过期扫描与 `InstantDeadAll`。

| 配置 | 默认 | 说明 |
| --- | --- | --- |
| `Session.Name` | `VID` | Cookie 名 |
| `Session.Expired` | `1200`（20 分钟） | **秒**，空闲过期；`0`/负数也取 20 分钟 |
| `Session.Size` | `64` | 会话 ID 字符数 |
| `Session.Salt` | `""` | 额外熵（改动使现有 ID 失效） |

`SitePool` 内置 1 秒一次的回收 ticker（`SetRecoverSession` 可调），`Close` 时最多等待 3 秒让用户 `Defer` 完成。

---

## 静态文件服务

`ServerHandlerStatic` 采用两阶段设计：

1. **阶段 A**：`os.Stat`（不打开文件）+ 缓存协商（`ETag` / `Last-Modified` / `If-None-Match` / `If-Modified-Since` / `If-Range`），命中 304 直接返回。
2. **阶段 B**：`os.Open` + `fstat` 与阶段 A 对比；文件被替换则重建响应头并重做协商，保证响应头与正文读的是同一文件版本。

**符号链接策略（无配置项，固定行为）**：

- 路径中的符号链接**会被跟随**，但解析后的真实路径必须仍在站点根目录内（`evalPathWithinRoot` + `realRootPath`）。
- 指向根外的符号链接、以及符号链接解析失败 → **403**；站点根目录本身无法解析 → **500**（配置错误）。
- Windows 上用 `internal/symlink` 兼容实现（Go 1.23+ 标准库不再解析目录联接 junction），避免“软链目录在 Windows 上失败”。

支持能力：

- `GET` / `HEAD`（其他方法 405，响应带 `Allow`）
- 单/多 `Range`、后缀区间（`bytes=-500`）、`If-Range`（仅强校验）
- 多段响应用 `multipart/byteranges`，单段用 `Content-Range`
- `ETag` 弱比较 / 强比较、`Cache-Control`、`Expires`（来自 `Header.Static[ext].PageExpired`）
- 单请求 `Range` 段数上限 100，防 `bytes=0-0,2-2,...` 放大
- 拒绝 FIFO/设备等非普通文件，避免阻塞 goroutine

---

## 自动证书（Let's Encrypt）

`cmd/main` 内置 `autocert.Manager`：

- 证书缓存到 `-CertCache` 目录，`RenewBefore` = 7 天
- 域名白名单由 `-AllowCertHost` 文件控制（每行一个域名，`#` 注释）
- 文件变更后自动热重载（按 `Create|Write` 位判断事件）
- 白名单为空 → **默认拒绝**自动申请
- 通过 `atomic.Pointer[autocert.HostPolicy]` 无锁替换策略，避免热重载与握手竞争
- `vweb.AutoCert` 在剩余寿命 < 3 天时向 `autocert` 索取新证书，并自动补 `acme-tls/1`、`http/1.1` 到 `NextProtos`

---

## 优雅关闭

```go
group := server.NewGroup()
group.ErrorLog.SetOutput(logFile)
group.Module = dynamic.Module          // 动态引擎注册表
group.CertManager = acmeManager        // 可选
// ... 加载配置、Start ...

go func() {
    <-sigCh
    group.Close()
}()
```

`Group.Close` 顺序：

1. 置 `closing` 并**关闸**：此后进入的请求直接 503，不再登记为在途请求
2. 停止所有监听（`ShutdownConn=true` 走 `http.Server.Shutdown`，否则立即 `Close`）
3. **排空在途请求**（含 `CONNECT` 隧道、`WebSocket` 等 hijack 后 `http.Server` 不会等待的连接），上限 `Group.CloseTimeout`（默认 5 秒，负值 = 不等待；超时打告警并继续）
4. 清理 `srvMan` 中的服务器
5. 关闭全部站点插件、清空动态模板缓存
6. 清理会话、全局数据、站点扩展数据（`Free` 触发 `Defer`，最多等 3 秒）
7. 关闭 `sitePool`

> 只有排空之后才释放会话/模板/代理，避免在途 handler 读到已销毁的会话（旧行为会返回 `has execute freed`）。
> 监听层面的热重启（`listenStop`）在 `ShutdownConn=true` 时给 `http.Server.Shutdown` 30 秒上限。

---

## 配置热重载

`cmd/main` 用 `fsnotify` 监视**主配置所在目录**，只有文件名是主配置或后缀命中 `*.site.*` / `*.listen.*` 的事件才触发重载：

```go
ok, err := group.LoadConfigFile("config.json")   // 按 mtime 判断，未变则返回 false
err = group.UpdateConfig(&conf)                  // 直接生效，不比较 mtime
```

| 变更 | 行为 |
| --- | --- |
| `Listen` 的 `CC`/`CS` 变化 | 重启该监听（新配置无效时继续用旧配置） |
| `Listen` 配置未变 | 不动，**不断开现有连接** |
| 站点新增/修改 | 重建配置快照、转发表、代理集合；旧 Transport 只回收空闲连接 |
| 站点删除 | 移出 `SitePool`/`SiteMan`、关闭插件与动态缓存、`Free` 会话 |
| `Directory`/`Dynamic` 变化 | 关闭该站点动态模板缓存（重新解析） |
| `Sites.Public.Connect` 非法 | **拒绝整次更新**，旧配置继续服务 |

加载期会拒绝整份配置的错误：`Identity` 为空/重复、`Connect` 规则语法错误、`Connect.Proxy` 未显式配置、TLS 证书加载失败、`LocalAddr` 无法解析。
`Forward` 规则的错误（`RedirectCode` 非法、正则编译失败、`Proxy` 名字不存在）**只记日志并跳过该规则**。

---

## 安全与并发说明

- **路径安全**：页面路径经 `path.Clean` 消解 `..`、拒绝绝对路径/UNC/盘符、`filepath.IsLocal` 校验，再由 `evalPathWithinRoot` 解析符号链接并确认仍在根目录内；Windows junction 由 `internal/symlink` 处理。
- **临时文件**：`SaveStatic` 用 `CreateTemp` + 同目录 `Rename` 原子提交；内容不完整可用 `Abort()` 丢弃临时文件、不发布半成品；以 `/` 结尾或最后一段无扩展名的路径按目录处理，自动补 `index.html`。
- **会话 ID**：`crypto/rand` 生成；ID 空间耗尽时不再回退时间种子，而是打时间戳 + 限流告警。
- **反射解包**：`builtin` 内部解引用上限 `maxIndirect = 64` 层，配合环检测防止自引用 `interface` 栈溢出。
- **容器转换**：`autoConvert` 限制递归层数，数字转换做位宽/溢出检查。
- **`Range`**：段数 > 100 忽略 `Range` 返回全量，防响应放大。
- **`CONNECT`**：空白名单 = 全拒；非法规则在加载期拒绝；`Connect.Proxy` 未显式配置直接拒绝更新。
- **热重载**：`srvConfigChanged` 比较配置快照，只有变更才重启监听，避免无谓断连。
- **并发安全**：`Route` 路由表、`ServerHandlerDynamic.pageCache`、`Sessions`、`Site.Extend` 等由 `sync.RWMutex` / `atomic` / `sync.Map` / `vmap` 保护；`SitePool` 的 ticker 与 `Close` 用 `closed` 位避免竞态。
- **`unsafe` 使用**：`builtin` 初始化时探测 `reflect.Value` 布局，仅在兼容且验证可用时启用，否则回退纯反射（兼容 Wasm / TinyGo / AppEngine）。

---

## 内置函数库 `builtin`

供动态模板 / 脚本层使用的安全反射工具集：

| 类别 | 函数 | 说明 |
| --- | --- | --- |
| 类型 | `Type` / `MustType` / `Value` / `New` / `Register` | 类型表达式解析（`"[]int"` / `"map[string]*Foo"` / `"chan bool"`）、零值构造、注册类型 |
| 创建 | `Make` / `Init` | `Make` 模拟内置 `make`；`Init` 沿指针链分配 nil 指针 |
| 访问 | `Get` / `GetUnexported` / `DepthField` | 按字段名/下标/数字字符串索引读取，支持 map/slice/array/struct/string/数值 |
| 修改 | `Set` / `SetUnexported` / `Delete` | 与 `Get` 对称的写入，带事务回滚 |
| 转换 | `Convert` / `To` | 数字位宽检查、字符串↔数字、容器元素级转换 |
| 复制 | `CopyStruct` / `CopyStructDeep` / `CopyStructUnexported` / `CopyStructDeepUnexported` | 浅拷贝（源空不覆盖）与深拷贝（含环检测、事务性） |
| 数值 | `Compute` | 字符串 `+`、整数位运算、浮点/复数四则运算 |
| 切片 | `GetSlice` / `SetSlice` / `Copy` / `Append` | 与切片表达式 / `copy` / `append` 语义对齐 |
| 通道 | `Send` / `Recv` / `TrySend` / `TryRecv` / `Close` | 带方向检查与 panic 兜底 |
| 比较 | `EQ` / `NE` / `LT` / `GT` / `LE` / `GE` / `And` / `Or` / `Not` | 含 NaN 无序语义、int↔uint↔float 精确比较 |
| 其他 | `Bool` / `Len` / `Cap` / `Panic` | 常用工具 |

```go
builtin.Set(&user, "Name", "张三", "Age", "18")   // 值自动转换
age, _ := builtin.Get(user, "Age")                // 返回 18
builtin.Init(&user, false)                        // 分配 nil 指针
```

---

## 贡献

欢迎通过 GitHub Issue / Pull Request 反馈问题或贡献代码。提交前请确保：

- `go build ./...` 通过；`go vet ./...` 检查（当前 `builtin/copy_unexported_test.go` 故意复制含 `sync.Once` 的测试结构，`vet` 会报 `copies lock value`，属预期告警）
- 关键路径覆盖测试（尤其并发、生命周期、路径安全）
- **配置 / 协议变更同步更新 `docs/` 与示例**（`docs/` 里的代码块可被 `Config.ParseReader*` 直接解析，请保持可解析）

---

## 许可

本项目基于仓库中 `license` 文件所示的许可证发布。若未附带该文件，请在使用前联系作者确认授权条款。

部分源自 Go 标准库的代码（如 `cmd/main/internal/base/signal*.go`、`internal/symlink` 的兼容实现）保留其 BSD 风格版权声明。

---

## 致谢

感谢所有依赖项目作者与贡献者的开源工作。
