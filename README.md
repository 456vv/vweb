# vweb

一个用 Go 编写的高性能、模块化、可扩展的 Web 服务器框架。内置多站点托管、动态模板执行、插件化 RPC/HTTP 通信、配置热重载、Let's Encrypt 自动证书、会话管理、URL 重写、静态文件服务等能力，并提供一套安全的反射函数库（`builtin`）供动态模板与脚本层调用。

---

## 特性

- **多站点托管**：一个进程管理多个站点，按 `Host` 隔离；支持通配符域名匹配（如 `*.example.com`）。
- **多监听地址**：通过配置即可同时启动任意数量的 `IP:Port` 监听；连接参数、服务器参数、TLS 均可独立配置，支持热重载。
- **动态模板执行**：同一站点可按文件后缀路由到不同动态引擎（`Yaegi`、`Ixgo`/`Igop`、`Wazero`/WASM）；支持源码缓存（`Cache`、`CacheParseTimeout`）与静态化缓存（`CacheStaticFileDir`、`CacheStaticTimeout`）。
- **路由能力**：
  - 精确匹配（`O(1)`）
  - 正则匹配（以 `^`、`$` 界定）
  - 通配符匹配（`[]*?\`）
  - 占位符匹配（如 `/user/{id}`、`b{id}b`）
  - 按 HTTP 方法分组（`Method("GET")`），方法表未命中回落 global 表
  - 三种注册方式：`Func`（`http.HandlerFunc`）、`Dot`（`func(Doter)`）、`Handle`（`http.Handler`）
- **反向代理 / URL 重写**：规则在配置加载阶段预编译；支持重定向（`RedirectCode`）、排除路径、连续匹配（`End`）。
- **插件系统**：
  - `PluginRPC`：基于 `net/rpc` 与 `ugorji/go/codec`（MessagePack）的连接池 RPC 客户端
  - `PluginHTTP`：基于 `http.Transport` 的反向代理 / 网关
  - `plugin` 包同时提供 `ServerRPC` 与 `ServerHTTP`，可独立部署为 RPC/HTTP 后端
- **会话管理**：可配置 Cookie 名称、ID 长度、空闲过期、加盐；提供 `Defer` 退出回调、`InstantDeadAll` 批量清理、并发受限的 Defer 执行。
- **全局缓存与会话**：基于 `vmap`，支持键级别过期、过期回调、遍历、重置。
- **静态文件服务**：支持 `GET/HEAD`、`Range`（单/多区间、后缀区间）、`ETag`、`If-None-Match`、`If-Range`、`Cache-Control`、`Last-Modified`、多段 `multipart/byteranges` 响应；拒绝 FIFO/设备等非普通文件。
- **HTTPS / TLS**：手动加载证书（PEM/DER/CRT）、多证书、`ClientCAs` 双向认证、可选密码套件、TLS 版本约束、`NextProtos` 配置、`autocert` 自动申请证书。
- **Let's Encrypt 自动证书**：白名单 `host.txt` 动态热重载，白名单为空时默认拒绝自动申请。
- **配置热重载**：主配置及子配置变更后自动重载并重建站点、服务器与插件；支持 `config.json`、`config.toml`、`config.yaml` 及对应的 `*.site.*`、`*.listen.*` 子配置。
- **优雅关闭**：服务组 `Close` 先关闸、再停监听、再排空在途请求（含 `hijack` 长连接，上限 `Group.CloseTimeout`），最后才释放会话/模板/代理；`ShutdownConn=true` 时使用 `http.Server.Shutdown`。
- **健壮性**：路径穿越 / 符号链接逃逸防护、临时文件原子提交、动态模板引用计数、并发安全 `map` 快照、`WASM` 头探测、BOM 兼容、`Range` 段数上限防放大攻击等。
- **内置函数库**：`builtin` 包提供动态模板可用的 `Get` / `Set` / `Make` / `Compute` / `Len` / `Append` / `Copy` / `Convert` / `Init` / `CopyStruct` / `CopyStructDeep` / `GetSlice` / `SetSlice` / `DepthField` / `Chan` 操作等，兼顾安全与性能。

---

## 快速开始

### 环境要求

- Go **1.22+**（推荐 1.25+，因为项目使用了 `errors.AsType`、`sync.WaitGroup.Go` 等较新的标准库特性；若需回退到低版本，请留意这些 API）。

### 编译

```bash
git clone https://github.com/456vv/vweb.git
cd vweb
go build -o vweb ./cmd/main
```

### 运行

```bash
./vweb -RootDir=/opt/vweb -ConfigFile=config.json -LogFile=error.log
```

**启动参数**

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-RootDir` | 程序所在目录 | 程序根目录（会 `chdir`） |
| `-ConfigFile` | `config.json` | 主配置文件路径，支持 `.json` / `.toml` / `.yaml` / `.yml` |
| `-LogFile` | `error.log` | 日志文件 |
| `-CertCache` | `ssl/auto` | Let's Encrypt 证书缓存目录 |
| `-AllowCertHost` | `ssl/auto/host.txt` | 自动申请证书的域名白名单文件 |

> 提示：**不带任何 flag 时会打印帮助后退出**（`flag.NFlag() == 0`）。

---

## 项目结构

```
vweb/
├── builtin/                 # 动态模板内置函数库（Get/Set/Make/Compute/Convert/CopyStruct…）
│   ├── boolean.go           # And/Or/Not/EQ/LT/GT/… 及带 NaN 语义的比较
│   ├── builtin.go           # Get/Set/Make/Init/CopyStruct 等反射工具
│   ├── chan.go              # 通道发送/接收/关闭
│   ├── number.go            # 动态算术运算
│   └── types.go             # 类型解析、转换、指针初始化
├── cmd/main/                # 可执行入口
│   ├── internal/base/       # 跨平台信号处理
│   ├── internal/dynamic/    # 动态引擎注册表（Yaegi / Ixgo / Wazero）
│   ├── func.go              # 自动证书白名单加载、子配置识别
│   └── main.go              # 主入口
├── plugin/                  # 可独立部署的 RPC/HTTP 服务器
│   ├── ServerHTTP.go        # 标准库 http.Server 封装（TLS/KeepAlive）
│   ├── ServerRPC.go         # 基于 ugorji/go/codec 的 RPC 服务器
│   └── tcpKeepAliveListener.go
├── server/                  # 服务组、监听器、配置解析
│   ├── config/Config.go     # 配置结构、子配置合并、公共配置拷贝
│   ├── Server.go            # http.Server 封装
│   ├── listener.go          # TCP/KeepAlive/TLS 监听器
│   ├── plugin.go            # 插件客户端管理
│   └── func.go              # 通配符域名、Header、路径安全
├── PluginRPC.go             # RPC 插件客户端
├── pluginHTTP.go            # HTTP 插件客户端
├── dot.go                   # Dot 上下文（模板点）
├── route.go                 # 路由系统
├── rewrite.go               # URL 重写
├── response.go              # Response 封装
├── serverHandlerDynamic.go  # 动态模板处理
├── serverHandlerStatic.go   # 静态文件处理
├── sessions.go              # 会话管理
├── Session.go               # 单个会话
├── Site.go                  # 站点与站点池
├── cookie.go                # Cookie 工具
├── defer.go                 # 延迟调用
├── func.go                  # 通用工具
├── reflect.go               # 反射调试输出
└── vweb.go                  # 包常量与上下文 key
```

---

## 配置文件

### 主配置 `config.json`

```jsonc
{
  "Servers": {
    "Public": {
      "CC": {
        "default": {
          "DisableKeepAlive": false,
          "KeepAlivePeriod": 180000,
          "Delay": false
        }
      },
      "CS": {
        "default": {
          "ReadTimeout": 15000,
          "WriteTimeout": 60000,
          "IdleTimeout": 60000,
          "DisableKeepAlives": false,
          "ShutdownConn": true
        }
      }
    },
    "Listen": {
      ":8080": {
        "Status": true,
        "CC": { "PublicName": "default" },
        "CS": { "PublicName": "default" }
      },
      ":8443": {
        "Status": true,
        "CC": { "PublicName": "default" },
        "CS": {
          "PublicName": "default",
          "TLS": {
            "RootCAs": [
              { "CertFile": "ssl/server.crt", "KeyFile": "ssl/server.key" }
            ],
            "MinVersion": 771,
            "NextProtos": ["h2", "http/1.1"]
          }
        }
      }
    }
  },
  "Sites": {
    "Public": {
      "Session": {
        "default": { "Name": "SID", "Size": 64, "Expired": 1200 }
      },
      "Header": {
        "default": {
          "MIME": { ".wasm": "application/wasm" }
        }
      }
    },
    "Site": [
      {
        "Status": true,
        "Name": "示例站点",
        "Identity": "example",
        "Host": ["example.com", "*.example.com"],
        "IndexFile": ["index.html", "index.go"],
        "Directory": {
          "Root": "/srv/web/example",
          "Virtual": ["/static/"]
        },
        "Session": { "PublicName": "default" },
        "Header":  { "PublicName": "default" },
        "Dynamic": {
          "Ext": [".go"],
          "Cache": true,
          "CacheParseTimeout": 300
        },
        "Forward": {
          "example.com": {
            "List": [
              {
                "Status": true,
                "Path": ["^/api/(.*)$"],
                "RePath": "/gateway/$1",
                "End": true
              },
              {
                "Status": true,
                "Path": ["^/ext/(.*)$"],
                "RePath": "http://api.internal/$1",
                "End": true,
                "Proxy": "default"
              }
            ]
          }
        },
        "Proxy": {
          "default": {
            "Protocols": ["http1", "http2"],
            "ResponseHeaderTimeout": 30000,
            "MaxIdleConnsPerHost": 32
          },
          "grpc": { "Protocols": ["h2c"] }
        },
        "Plugin": {
          "HTTP": {
            "gw": {
              "Status": true,
              "Addr": "127.0.0.1:9000",
              "Scheme": "http",
              "Timeout": 3000
            }
          }
        },
        "ErrorPage": {
          "404": "404.html",
          "500": "500.html"
        }
      }
    ]
  }
}
```

> 时间单位说明：`Conn` / `Server` / `SitePlugin` 的超时字段均为**毫秒**；`SiteSession.Expired`、`SiteDynamic.CacheParseTimeout`、`SiteHeaderType.PageExpired` 为**秒**；`Conn.Linger` 为**秒**。
>
> 布尔字段为「反向开关」：例如 `DisableKeepAlive: true` 表示禁用长连接，`ShutdownConn: true` 表示优雅关闭。

### 子配置文件

主配置所在目录下的以下文件会被自动加载并合并：

- `*.site.json` / `*.site.yaml` / `*.site.yml` / `*.site.toml`：按 `Identity` 合并站点（同名替换、异名追加）
- `*.listen.json` / `*.listen.yaml` / `*.listen.yml` / `*.listen.toml`：合并监听地址（同名覆盖）

TOML 示例：

```toml
[[Site]]
Status = true
Name = "示例站点"
Identity = "example"
Host = ["example.com"]
IndexFile = ["index.html"]

[Site.Directory]
Root = "/srv/web/example"
```

> 说明：主配置支持 `.json` / `.toml` / `.yaml` / `.yml`；`ParseFiles` 会一次性加载主配置 + 目录内全部子配置，任一失败则整体不生效（事务性）。

---

## 路由

`vweb.Route` 实现了 `http.Handler`，可直接交给 `http.Server`。三种注册方式：

- `Func(url, func(http.ResponseWriter, *http.Request))` —— 标准处理函数
- `Dot(url, func(vweb.Doter))` —— 可注册多个，按顺序执行，写响应后停止
- `Handle(url, http.Handler)` —— 任意标准 `http.Handler`（中间件、`http.FileServer` 等）

```go
route := new(vweb.Route)

// 未匹配到任何路由时的兜底处理；不设置则返回 404
route.HandlerDefault = func(w http.ResponseWriter, r *http.Request) {
    http.Error(w, "not found", http.StatusNotFound)
}

// 精确匹配（O(1)）
route.Func("/health", func(w http.ResponseWriter, r *http.Request) {
    w.Write([]byte("ok"))
})

// 正则匹配（以 ^ 开头或 $ 结尾）
route.Func(`^/api/v\d+/`, func(w http.ResponseWriter, r *http.Request) { /* ... */ })

// 通配符匹配（path.Match 语义，* 不跨 /）
route.Func("/static/*", func(w http.ResponseWriter, r *http.Request) { /* ... */ })

// 占位符匹配
route.Dot("/user/{id}", func(d vweb.Doter) {
    params, _ := d.Context().Value(vweb.URLParamsContextKey).(map[string]string)
    d.Response().WriteString("id=" + params["id"])
})

// 任意 http.Handler（与 Func / Dot 一样，Method 视图同样可用）
route.Handle("/upload", http.MaxBytesHandler(uploadHandler, 1<<20))
```

### 按 HTTP 方法分组

`Method` 返回一个只匹配该方法的注册视图：同一路径可以给不同方法注册不同处理函数，互不覆盖。

```go
route.Method(http.MethodGet).Func("/user/{id}", getUser)      // GET    /user/42
route.Method(http.MethodPost).Func("/user", createUser)      // POST   /user
route.Method(http.MethodPut).Handle("/user/{id}", putHandler)
route.Method(http.MethodDelete).Dot("/user/{id}", deleteDot)

// 方法名不区分大小写；""、"*"、"ANY" 等价于不限定方法（global 表）
route.Method("*").Func("/legacy", legacyHandler)
```

匹配顺序（`ServeHTTP` 内）：

1. 请求方法对应的路由表：精确匹配 → 正则 / 通配符 / 占位符（按注册顺序）
2. `HEAD` 未单独注册时，回落 `GET` 表
3. global 表（`Func` / `Dot` / `Handle` 直接注册的路由，任意方法）
4. `HandlerDefault`，未设置则返回 404（并带 `Connection: close`）

删除注册：处理函数传 `nil` 即删除，作用域与注册一致：

```go
route.Func("/health", nil)                   // 删除 global 的 /health
route.Method("GET").Func("/user/{id}", nil)  // 只删 GET，POST/PUT 不受影响
```

占位符规则：

- `{name}` 提取任意非空值
- `b{id}b` 支持前后缀
- 不允许相邻占位符 `{a}{b}`
- 参数解析结果以 `map[string]string` 存入请求 context，键为 `vweb.URLParamsContextKey`

> 提示：精确路径走 `O(1)` 表并优先于模式路由；正则表达式自身决定是否匹配尾斜杠，其余路由要求目录性一致（注册 `/a/` 不会匹配 `/a`）。配置 `SetSiteMan` 后，`ServeHTTP` 会先按 `Host` 选站，并把 `*Site`、`Router` 分别放入 `SiteContextKey`、`RouterContextKey`。

---

## 插件系统

### RPC 插件（`PluginRPC`）

服务端与客户端均使用 **`ugorji/go/codec`** 的 `MessagePack` 编解码（非 `gob`）。`Register` 为空实现，类型字段的接口支持通过 `MsgpackHandle` 的 `MapType` / `SetExt` 配置。

```go
import (
    "github.com/456vv/vweb/v3"
    "github.com/456vv/vconnpool/v3"
)

c := &vweb.PluginRPCClient{
    ConnPool: vconnpool.NewPool(),
    Addr:     "127.0.0.1:9001",
    Path:     "/_rpc",
}
rpc, err := c.Connection()
if err != nil { /* ... */ }
defer rpc.Close() // 连接回池；失败场景请用 Discard

var reply string
err = rpc.Call("Example.Hello", "world", &reply)
```

服务端可使用 `plugin.NewServerRPC()`：

```go
import "github.com/456vv/vweb/v3/plugin"

srv := plugin.NewServerRPC()
srv.RegisterName("Example", new(ExampleService))
srv.HandleHTTP("/_rpc", "/_rpc/debug") // 开启 HTTP CONNECT 隧道 + 只读 debug 页
srv.Addr = ":9001"
srv.ListenAndServe()
```

### HTTP 插件（`PluginHTTP`）

```go
c := &vweb.PluginHTTPClient{
    Tr:     &http.Transport{},
    Addr:   "127.0.0.1:9000",
    Scheme: "http",
    Host:   "backend",
}
p, _ := c.Connection()
// p 直接实现 http.Handler
http.ListenAndServe(":8080", p)
```

> `pluginHTTP` 会剥离逐跳标头（`Connection` / `Keep-Alive` / `Transfer-Encoding` 等），`RoundTrip` 使用请求自身的 context，可被上层路由异步调用。

### 上游代理（`Proxy`）

`Forward` 的 `RePath` 重写成 http/https 绝对 URL 时，请求会被反向代理到该上游，并在响应返回后写回客户端。

三级配置，逐级覆盖：`Sites.Public.Proxy` → `Site.Proxy` → `Forward.List[].Proxy`。
规则层按名字引用站点层条目，名字为空或不存在时使用 `default`；条目可用 `PublicName` 引用公共模板。

| 配置 | 说明 |
|---|---|
| `Protocols` | `http1` / `http2`（默认两者都开，https 下自动 ALPN）/ `h2c`（明文 HTTP/2，必须单独占用一个代理，不能与 http1/http2 组合）/ `http3`（QUIC，需要 https 上游） |
| `Addr` / `Scheme` | 非空表示"固定上游"，覆盖 RePath 里的主机；为空则以绝对 URL 为准 |
| `HostMode` | `target`（默认，Host 用上游）/ `preserve`（透传客户端 Host） |
| `DisableForwarded` | 关闭 `X-Forwarded-For/Proto/Host` 补全（默认开启，追加而非覆盖） |
| `DisableErrorPage` | 失败时不使用站点 `ErrorPage`，直接回纯文本 |
| `MaxBodySize` | 请求体上限（字节），0 表示不限；超限返回 413 |
| 传输层字段 | 与 `SitePlugin` 的 HTTP 段一致（`ProxyURL`、超时、连接数、`TLS`、`ForceAttemptHTTP2` 等）；默认以 `http.DefaultTransport` 为底，不会出现"零值 Transport 无超时、不走环境代理"的问题 |

> 重写结果只要是被 `ProxyIsTarget` 认可的 http/https 绝对 URL，即使规则 `End: false` 也会走代理，不再落到静态文件查找。
> `Upgrade` 请求（WebSocket 等）在响应为 101 时自动 Hijack 并双向透传；`Trailer` 会被透传（gRPC 依赖此行为）。
> 热重载替换代理配置时，旧 Transport 只回收空闲连接，正在处理的请求不受影响。

---

## 动态模板

`ServerHandlerDynamic` 依据文件第一行（注释）或 WASM 文件头选择动态引擎：

- 首行 `// yaegi` → Yaegi
- 首行 `// igop` / `// ixgo` → Ixgo
- 首行 `// wasm-01000000` 或 WASM 二进制（`\0asm`）→ Wazero
- 其他：文件第一行**必须**是 `// <engine>` 注释（除 WASM 外）

一个动态文件示例：

```go
// yaegi
package main

import "github.com/456vv/vweb/v3"

func Main(d vweb.Doter) {
    d.Response().WriteString("Hello, " + d.Request().URL.Path)
}
```

请求路径会映射为执行入口函数名：

- `index.go` → `Main`
- `about.go` → `About`
- `foo-bar.go`（含非标识符字符）→ `Main`

`ServerHandlerDynamic` 通过引用计数（`refCountedTemplater`）保证并发 `Execute` 与 `Close` 不冲突：即使站点热重载替换了处理器，进行中的请求仍能完成，底层引擎只 `Close` 一次。

---

## 会话与缓存

```go
// 在 Dot 中访问
s := d.Session()      // Sessioner
s.Set("uid", 42)
uid := s.Get("uid")
s.SetExpired("token", 5*time.Minute)
s.SetExpiredCall("token", 5*time.Minute, func(v any) {
    log.Println("token expired:", v)
})
s.Defer(func() { log.Println("session destroyed") })

g := d.Global()       // Globaler
g.Set("site_version", "v1")
```

`Sessions` 统一负责会话 ID 生成（`crypto/rand` + 可选 `Salt`）、Cookie 写入（`HttpOnly`、`SameSite=Lax`、在 HTTPS 下自动 `Secure`）、后台过期扫描、`InstantDeadAll` 批量清理。`SitePool` 内置 1 秒一次的回收 `ticker`，`Close` 时最多等待 3 秒让用户 `Defer` 完成。

---

## 静态文件服务

`ServerHandlerStatic` 采用两阶段设计：

1. **阶段 A**：受限 `Stat`（受符号链接策略约束，不打开目标文件）+ 缓存协商（`ETag` / `Last-Modified` / `If-None-Match` / `If-Modified-Since` / `If-Range`），命中 304 直接返回，不打开文件。
2. **阶段 B**：受限 `Open` + `fstat` 与阶段 A 对比；若被替换，重建响应头并重做协商，保证响应头与正文读同一文件版本。

符号链接策略由 `Site.Directory.FollowSymlinks` 控制：

- `FollowSymlinks=false`（默认）：**拒绝符号链接**（nginx `disable_symlinks on` 语义），请求路径中任何组件是符号链接都返回 403，无需部署信任声明。
- `FollowSymlinks=true`：跟随符号链接但限制在根目录内（Unix 由 `os.Root` 内核级保证，`openat2 RESOLVE_BENEATH`；Windows 由 `internal/symlink` 兼容实现解析后校验，因 stdlib `filepath.EvalSymlinks` 在 Windows 上解析软连接不可靠），指向根外的符号链接返回 403。

路径解析采用受限根句柄（`os.Root` / Linux `openat2`），单次请求的解析 syscall 从 O(路径深度) 降为 O(1)，消除逐组件 `EvalSymlinks` 放大（VW-08）。

支持能力：

- `GET` / `HEAD`（其他方法返回 405）
- 单 / 多 `Range`、后缀区间（`bytes=-500`）、`If-Range`（仅强校验）
- 多段响应用 `multipart/byteranges`，单段响应用 `Content-Range`
- `ETag` 弱校验 / 强校验、`Cache-Control`、`Expires`
- 单请求 `Range` 段数上限 100，防止 "bytes=0-0,2-2,..." 放大攻击
- 拒绝 FIFO/设备等非普通文件，避免阻塞 goroutine

---

## 自动证书（Let's Encrypt）

`cmd/main` 内置 `autocert.Manager`：

- 证书缓存到 `-CertCache` 目录
- 域名白名单由 `-AllowCertHost` 文件控制（每行一个域名，`#` 注释）
- 文件变更后自动热重载
- 白名单为空时**默认拒绝**自动申请
- 通过 `atomic.Pointer[autocert.HostPolicy]` 无锁替换策略，避免热重载与握手竞争

---

## 优雅关闭

```go
group := server.NewGroup()
// ... 加载配置、启动 ...

base.StartSigHandlers()

go func() {
    <-base.Interrupted
    group.Close()
}()
```

`Group.Close` 会：

1. 置关闭标志并**关闸**：此后进入的请求直接返回 `503`，不再登记为在途请求
2. 停止所有监听（`ShutdownConn=true` 时走 `http.Server.Shutdown`，否则立即断开连接）
3. **排空在途请求**：等待仍在执行的 handler 结束（含 `CONNECT` 隧道、`WebSocket` 等
   `hijack` 后的长连接——这些 `http.Server` 自己不会等），上限由 `Group.CloseTimeout`
   控制（默认 5 秒，负值表示不等待；超时会打印告警并继续关闭）
4. 清理 `srvMan` 中的服务器
5. 关闭全部站点插件、清空动态模板缓存
6. 清理会话、全局数据、站点扩展数据（`Free` 触发 `Defer`，最多等待 3 秒）
7. 关闭 `sitePool`

> 第 3 步是 VW-16 的修复点：以前 `Close` 在断开连接后立刻 `Free`/`Reset` 会话，
> 仍在执行的 handler 会读到已被清空的会话（并且它的 `Defer` 返回 `has execute freed`）。
> 现在会话/站点资源只在排空之后释放。确实需要“立刻释放、不等在途请求”时，
> 把 `CloseTimeout` 设为负值（例如进程被强杀的兜底路径）。

---

## 安全与并发说明

- **路径安全**：动态页 `resolvePagePath` / `resolveVirtualPath` 会规范化 `..`、拒绝绝对路径与 UNC、`filepath.IsLocal` 校验、`evalPathWithinRoot` 解析符号链接后再次校验，防止穿越站点根目录；静态页由受限根句柄保证（见「静态文件服务」），零值默认拒绝符号链接。
- **临时文件**：`SaveStatic` 使用 `CreateTemp` + 同目录 `Rename` 原子提交；写入失败不发布半成品。以 `/` 结尾或最后一段无扩展名的路径按目录处理，自动补 `index.html`（如 `blog/` → `blog/index.html`）；边写响应边落盘发现内容不完整时用 `.Abort` 丢弃临时文件、不发布。
- **会话 ID**：`crypto/rand` 生成；ID 空间耗尽时不再回退到时间种子，而是打时间戳 + 限流告警。
- **反射解包**：`builtin.InDirect` 限制 64 层，防止自引用 `interface` 栈溢出。
- **容器转换**：`autoConvert` 限制递归 256 层，数字转换做位宽 / 溢出检查。
- **`Range`**：段数 > 100 忽略 `Range` 返回全量，防响应放大。
- **热重载**：`srvConfigChanged` 比较配置快照，只有变更才重启监听，避免无谓断连。
- **并发安全**：`Route.list`、`ServerHandlerDynamic.pageCache`、`Sessions`、`Site.Extend` 均使用 `sync.RWMutex` / `atomic` / `sync.Map` 保护；`SitePool.start` 与 `Close` 通过 `closed` 标志避免 `ticker` 与关闭竞态。
- **`unsafe` 使用**：`builtin` 在初始化时探测 `reflect.Value` 布局，仅在兼容且验证可用时启用，否则回退纯反射路径（兼容 Wasm / TinyGo / AppEngine 等）。

---

## 内置函数库 `builtin`

供动态模板 / 脚本层使用的安全反射工具集，主要 API：

| 类别 | 函数 | 说明 |
| --- | --- | --- |
| 类型 | `Type` / `MustType` / `Value` / `New` / `Register` | 类型表达式解析（`"[]int"` / `"map[string]*Foo"` / `"chan bool"` 等）、零值构造、注册新类型 |
| 创建 | `Make` / `Init` | `Make` 模拟内置 `make`（slice/map/chan/func）；`Init` 沿指针链分配 nil 指针，可选零值化 |
| 访问 | `Get` / `GetUnexported` / `DepthField` | 按字段名 / 下标 / 标签 / 数字字符串索引读取，支持 map / slice / array / struct / string / 数值 |
| 修改 | `Set` / `SetUnexported` / `Delete` | 与 `Get` 对称的写入，带事务回滚；`Set` 写嵌入指针路径时按需分配，失败时回滚 |
| 转换 | `Convert` / `To` | 通用转换，含数字位宽检查、字符串↔数字、容器元素级转换 |
| 复制 | `CopyStruct` / `CopyStructDeep` / `CopyStructUnexported` / `CopyStructDeepUnexported` | 浅拷贝（源空不覆盖）与深拷贝（含环检测、事务性）；默认仅复制导出字段，`*Unexported` 变体允许 unsafe 写入未导出字段（仅可信代码） |
| 数值 | `Compute` | 字符串 `+`、整数位运算、浮点 / 复数四则运算 |
| 切片 | `GetSlice` / `SetSlice` / `Copy` / `Append` | 与 Go 切片表达式 / `copy` / `append` 语义对齐 |
| 通道 | `Chan` / `Send` / `Recv` / `TrySend` / `TryRecv` / `Close` | 带方向检查与 panic 兜底 |
| 比较 | `EQ` / `NE` / `LT` / `GT` / `LE` / `GE` / `And` / `Or` / `Not` | 含 NaN 无序语义、int↔uint↔float 精确比较、`interface` 相等 panic 兜底 |
| 其他 | `Bool` / `Len` / `Cap` / `Panic` / `ExecFunc` | 常用工具 |

> 示例：
> ```go
> builtin.Set(&user, "Name", "张三", "Age", "18")   // 值自动转换
> age, _ := builtin.Get(user, "Age")                // 返回 18
> builtin.Init(&user)                               // 分配 nil 指针
> ```

---

## 贡献

欢迎通过 GitHub Issue / Pull Request 反馈问题或贡献代码。提交前请确保：

- `go build ./...` 与 `go vet ./...` 通过
- 关键路径覆盖测试（尤其并发、生命周期、路径安全）
- 配置 / 协议变更请同步更新文档与示例

---

## 许可

本项目基于仓库中 `LICENSE` 文件所示的许可证发布。若未附带 `LICENSE` 文件，请在使用前联系作者确认授权条款。

部分源自 Go 标准库的代码（如 `cmd/main/internal/base/signal*.go`）保留其 BSD 风格版权声明。

---

## 致谢

感谢所有依赖项目作者与贡献者的开源工作。