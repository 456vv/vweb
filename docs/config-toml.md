# 完整 TOML 配置示例

> 字段含义、单位与默认值见 [config-servers.md](config-servers.md) 与 [config-sites.md](config-sites.md)；
> 加载/合并/校验规则见 [configuration.md](configuration.md)。

TOML 与 JSON 等价。启动：`-ConfigFile=config.toml`。

---

## 1. TOML 写法上的四个雷区

| 雷区 | 错误写法 | 正确写法 | 原因 |
| --- | --- | --- | --- |
| 带点的 map 键 | `[Sites.Site.Header.Static..html]` | `[Sites.Site.Header.Static.".html"]` | 点号是表分隔符，键本身含点必须加引号 |
| 以 `*` 开头的键 | `[Host.*]` | `["*"] = ...` 或 `[Sites.Site.Forward."*"]` | 无引号时 `*` 非法 |
| 顶层数组 | `[[Sites.Site]]` ✅ / `Sites.Site = [ ... ]` ❌ | 用 `[[Sites.Site]]` 数组表 | TOML 文档根必须是表，不能是数组 |
| 键的先后顺序 | 先写子表再写父表字段 | **父表的标量字段写在子表之前** | 一旦进入 `[A.B]`，后面的键都属于 `A.B`，不能再回头写 `[A]` 的字段 |

其它：

- 键**大小写敏感**吗？`pelletier/go-toml` 匹配时大小写不敏感，但**请与示例保持一致**（首字母大写），避免歧义。
- 内联表（`{ ... }`）只能写在一行内，且**之后不能再扩展**同名表。
- `ParseFiles` 路径下 TOML 是**非严格**解析（未知字段静默忽略）；`Config.ParseReaderTOML` 才是严格模式。

---

## 2. 最小可用配置

```toml
[Servers.Listen.":8080"]
Status = true
CC = {}
CS = {}

[[Sites.Site]]
Status = true
Identity = "static"
Host = ["127.0.0.1:8080", "localhost:8080"]
IndexFile = ["index.html"]

[Sites.Site.Directory]
Root = "wwwroot"
```

---

## 3. 完整示例

```toml
# ============ Servers.Public ============

[Servers.Public.CC.default]
DisableKeepAlive = false
KeepAlivePeriod = 30000      # 毫秒
Linger = 0                   # 秒
Delay = false
ReadBuffer = 0
WriteBuffer = 0

[Servers.Public.CS.default]
ReadHeaderTimeout = 10000    # 毫秒
IdleTimeout = 60000          # 毫秒
MaxHeaderBytes = 1048576     # 字节
DisableKeepAlives = false
ShutdownConn = true
DisableGeneralOptionsHandler = false

[Servers.Public.CS.https]
PublicName = "default"

[Servers.Public.CS.https.TLS]
NextProtos = ["h2", "http/1.1"]
CipherSuites = []            # 空 = 自动挑安全套件
SessionTicketsDisabled = false
DynamicRecordSizingDisabled = false
MinVersion = 771             # TLS 1.2
MaxVersion = 772             # TLS 1.3
ClientCAs = []

[[Servers.Public.CS.https.TLS.RootCAs]]
CertFile = "ssl/example.crt"
KeyFile = "ssl/example.key"

# ============ Servers.Listen ============

[Servers.Listen.":8080"]
Status = true

[Servers.Listen.":8080".CC]
PublicName = "default"

[Servers.Listen.":8080".CS]
PublicName = "default"

[Servers.Listen.":8443"]
Status = true

[Servers.Listen.":8443".CC]
PublicName = "default"

[Servers.Listen.":8443".CS]
PublicName = "https"

# ============ Sites.Public.Header ============

[Sites.Public.Header.default.Static."*"]
PageExpired = 86400          # 秒

[Sites.Public.Header.default.Static."*".Header]
X-Content-Type-Options = ["nosniff"]

[Sites.Public.Header.default.Static.".html"]
PageExpired = 60

[Sites.Public.Header.default.Static.".html".Header]
Cache-Control = ["public, max-age=60"]

[Sites.Public.Header.default.Dynamic."*"]
PageExpired = 0

[Sites.Public.Header.default.Dynamic."*".Header]
Cache-Control = ["no-store"]

[Sites.Public.Header.default.MIME]
".js" = "application/javascript; charset=utf-8"
".css" = "text/css; charset=utf-8"
".wasm" = "application/wasm"
".bak" = ""                  # 空值 = 封禁该后缀（403）

# ============ Sites.Public.Session ============

[Sites.Public.Session.default]
Name = "VID"
Expired = 1200               # 秒（= 20 分钟）
Size = 64
Salt = ""

[Sites.Public.Session.long]
PublicName = "default"
Expired = 604800             # 7 天（秒）

# ============ Sites.Public.Dynamic ============

[Sites.Public.Dynamic.default]
Ext = [".go", ".md"]
Cache = true
CacheParseTimeout = 60       # 秒；0 = 永不过期
CacheStaticFileDir = ""
CacheStaticTimeout = 0

# ============ Sites.Public.Proxy ============

[Sites.Public.Proxy.default]
Protocols = ["http1", "http2"]
DialTimeout = 10000
DataTimeout = 300000
HalfCloseTimeout = 30000
KeepAlive = 30000
FallbackDelay = 300
TLSHandshakeTimeout = 10000
MaxIdleConns = 100
MaxIdleConnsPerHost = 32
MaxConnsPerHost = 0
IdleConnTimeout = 90000
ResponseHeaderTimeout = 30000
ExpectContinueTimeout = 1000
MaxResponseHeaderBytes = 0
ForceAttemptHTTP2 = true
HostMode = "target"
XForwardedEnable = true      # 默认 false
ErrorPageEnabled = true      # 默认 false
MaxBodySize = 0              # 字节，0 = 不限
ProxyConnectHeader = { X-Trace = ["abc"] }

# ============ Sites.Public.Plugin ============

[Sites.Public.Plugin.RPC.default]
Status = true
Addr = "127.0.0.1:9001"
Timeout = 5000
KeepAlive = 30000
FallbackDelay = 300
IdeConn = 10
Path = "/_goRPC_"
MaxConn = 100

[Sites.Public.Plugin.HTTP.gateway]
Status = true
Addr = "127.0.0.1:9000"
Scheme = "http"
Host = "backend"
Timeout = 3000
IdleConnTimeout = 90000
MaxIdleConnsPerHost = 32
ForceAttemptHTTP2 = true

# ============ Sites.Public.Forward / Connect ============

[Sites.Public.Forward.fallback]

[[Sites.Public.Forward.fallback.List]]
Status = true
Path = ["^/healthz$"]
RePath = "/healthz.html"
End = true

[[Sites.Public.Connect]]
Status = false
Proxy = "default"            # 必须是 Sites.Public.Proxy 里显式存在的名字
Allow = ["*:443", "*.example.com", "10.0.0.0/8"]
Deny = ["169.254.169.254:80"]

# ============ 站点 example ============

[[Sites.Site]]
Status = true
Name = "主站"
Identity = "example"
Host = ["example.com", "www.example.com", "127.0.0.1:8080"]
IndexFile = ["index.html", "index.md"]

[Sites.Site.Directory]
Root = "wwwroot/example"
Virtual = ["wwwroot/shared/static", "/data/uploads"]   # 文件系统路径，不是 URL 前缀

[Sites.Site.Dynamic]
PublicName = "default"

[Sites.Site.Header]
PublicName = "default"

[Sites.Site.Session]
PublicName = "long"

[Sites.Site.Forward."*"]
PublicName = "fallback"

[Sites.Site.Proxy.api]
PublicName = "default"
Addr = "10.0.0.9:8080"
Host = "api.internal"
Protocols = ["http1"]
DataTimeout = 60000
MaxIdleConnsPerHost = 64

[Sites.Site.Proxy.grpc]
Protocols = ["h2c"]          # h2c 必须独占一个代理条目
ResponseHeaderTimeout = 0

[Sites.Site.Proxy.ws]
Protocols = ["http1"]
DataTimeout = 300000
HalfCloseTimeout = 30000
DisableCompression = true

[Sites.Site.Proxy.exit]
ProxyURL = "http://user:pass@10.0.0.1:3128"
DialTimeout = 5000

[Sites.Site.Plugin.RPC.user]
PublicName = "default"
Status = true
Addr = "127.0.0.1:9001"

[Sites.Site.Plugin.HTTP.weather]
PublicName = "gateway"
Status = true
Addr = "api.weather.example.com:443"
Scheme = "https"

[Sites.Site.Plugin.HTTP.weather.TLS]
ServerName = "api.weather.example.com"
NextProtos = ["h2", "http/1.1"]

[Sites.Site.ErrorPage]
"404" = "404.html"
"500" = "500.html"

# ============ 站点 api（第二个站点） ============

[[Sites.Site]]
Status = true
Name = "API 网关"
Identity = "api"
Host = ["api.example.com"]
IndexFile = ["index.html"]

[Sites.Site.Directory]
Root = "wwwroot/api"

[Sites.Site.Proxy.api]
PublicName = "default"
Protocols = ["http1"]

[[Sites.Site.Forward."api.example.com".List]]
Status = true
Path = ["^/v1/(.*)$"]
ExcludePath = ["^/v1/health$"]
RePath = "http://127.0.0.1:8081/$1"
End = true
Proxy = "api"

[[Sites.Site.Forward."api.example.com".List]]
Status = true
Path = ["^/legacy/(.*)$"]
RePath = "https://legacy.example.com/$1"
RedirectCode = 308
End = true
```

---

## 4. 子配置文件

| 文件 | 顶层结构 |
| --- | --- |
| `*.site.toml` | `[[Site]]`（TOML 无法表达顶层数组，用数组表包一层） |
| `*.listen.toml` | `[":9090"]` 这样的表（`map[string]Listen`） |

```toml
# example.site.toml —— 注意包裹用的 [[Site]]，与主配置的 [[Sites.Site]] 不同
[[Site]]
Status = true
Identity = "example"        # 同名 → 整条替换
Host = ["example.com"]
IndexFile = ["index.html"]

[Site.Directory]
Root = "wwwroot/example"

[[Site]]
Status = true
Identity = "blog"           # 异名 → 追加
Host = ["blog.example.com"]
IndexFile = ["index.html"]

[Site.Directory]
Root = "wwwroot/blog"
```

```toml
# example.listen.toml
[":9090"]
Status = true

[":9090".CS]
PublicName = "default"
```

---

## 5. TOML 与 JSON 的写法对照

| 场景 | JSON | TOML |
| --- | --- | --- |
| 键含点 / 特殊字符 | `".html": {...}` | `[表.".html"]` 或 `".html" = ...` |
| 数组里放对象 | `[{...},{...}]` | `[[表]]` 数组表（推荐）或 `[{ ... }, { ... }]` 内联 |
| 空表 | `"CC": {}` | `CC = {}`（或直接写 `[Listen.CC]` 段） |
| 嵌套 map | 任意深度 | 每层一个 `[]` 段 |
| header map | `{"X-A": ["1","2"]}` | `X-A = ["1", "2"]` |
| 空数组 | `[]` | `[]` |
| null | `null` | **没有 null**：省略该键 |

> TOML 没有 `null`。所以“显式关闭”只能靠布尔/数值字段，不能把指针字段（如 `TLS`）置空
> —— 想关闭继承来的 TLS，只能换个不引用它的 `CS`。

---

## 6. 校验

```bash
# 严格解析（未知字段报错），可用来发现字段名拼写错误
# 见 config.ParseReaderTOML
go test ./server/config/ -run TestToml
```
