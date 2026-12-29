# `Sites` 段字段参考

覆盖 `Sites.Public.*`、`Sites.Site[]` 以及 `Forward` / `Proxy` / `Plugin` / `Dynamic` / `Header` / `Session` / `Connect` 子结构。
加载、合并与引用规则见 [configuration.md](configuration.md)；动态模板与静态化见 [dynamic.md](dynamic.md)。

```
Sites
├── Public                                  ← 公共模板（按名字被站点引用）
│   ├── Header   map[string]SiteHeader
│   ├── Session  map[string]SiteSession
│   ├── Dynamic  map[string]SiteDynamic
│   ├── Forward  map[string]SiteForwards
│   ├── Proxy    map[string]SiteProxy
│   ├── Plugin   { RPC, HTTP: map[string]SitePlugin }
│   └── Connect  []SiteConnect             ← 组级 CONNECT 网关
└── Site []Site                             ← 站点
```

---

## 1. `Site`（`Sites.Site[i]`）

| 字段 | 类型 | 默认 | 说明与注意 |
| --- | --- | --- | --- |
| `Status` | bool | **`false`** | 站点是否上线。`false` 时不会建 `Site`、不加载目录/转发，插件会被清理，等同于不存在（但仍参与 `Identity` 唯一性校验）。 |
| `Name` | string | `""` | 别名。**当前未参与任何逻辑**（日志与调试也不会输出），纯备注字段。 |
| `Identity` | string | **必填**（空则配置被拒） | 站点唯一码，同一份配置内必须唯一。它是 `SitePool` 的键、`Site.PoolName()` 的返回值，也是插件/动态模板作用域的归属。热重载靠它判断“同一个站点”。 |
| `Host` | []string | 空 | 绑定域名。匹配顺序：**精确** → 贬域名（把标签从左往右逐个换成 `*`，端口保留）。支持 `"example.com"`、`"*.example.com"`、`"*.*.example.com"`、IP；`"*"` 只对**单标签** Host（如 `localhost`）有效。**非 80/443 端口必须带端口**（如 `"example.com:8080"`），否则匹配不到（`r.Host` 含端口）。详见下方“`Host` 匹配规则详解”。 |
| `Forward` | map[host]SiteForwards | 空 | 键是 **Host 匹配模式**（不是名字！），值是转发规则列表。见第 2 节。 |
| `Proxy` | map[name]SiteProxy | 空 | 站点可复用的上游出口（连接池）。见第 3 节。 |
| `Plugin` | `{RPC, HTTP}` | 空 | 插件客户端集合。见第 4 节。 |
| `Directory` | `{Root, Virtual}` | 空 | 站点根目录。见第 6 节。 |
| `IndexFile` | []string | 空 | 目录请求的默认页，按顺序探测。**空数组 = 目录请求 404**（不会自动补 `index.html`）。 |
| `Dynamic` | `SiteDynamic` | 空 | 动态后缀与模板缓存。见第 5 节与 [dynamic.md](dynamic.md)。 |
| `Header` | `SiteHeader` | 空 | 响应头与 MIME。见第 7 节。 |
| `Log` | `SiteLog` | 空 | **预留未实现**：`Level` 只有 `0`（禁用），`Directory` 不生效。 |
| `ErrorPage` | map[code]path | 空 | 错误页，键是状态码字符串（`"404"`、`"403"`、`"502"`、`"504"`、`"413"`），值相对当前根目录。见本节末尾“错误页”。 |
| `Session` | `SiteSession` | 空 | 会话。见第 8 节。 |

### `Host` 匹配规则详解

`Site.Host` 由 `vweb.SiteMan.Get` 匹配（`vweb.derogatoryDomain`）。请求 `Host: a.b.example.com:8080` 时按以下顺序查找，命中即停：

```
a.b.example.com:8080      ← 精确
*.b.example.com:8080      ← 把第 1 个标签换成 *
*.*.example.com:8080      ← 把前 2 个标签换成 *
*.*.*.com:8080
*.*.*.*:8080              ← 最后一个候选（全 * + 原端口）
```

**只有这些候选，没有额外的 `*` / `*:端口` 兜底。** 把标签数记为 N，候选总数 = N + 1（含精确）。
由此可得几条容易踩的结论：

| 请求 Host | 候选（去掉精确项） | 能匹配的 `Site.Host` 写法 |
| --- | --- | --- |
| `localhost` | `*` | `"*"` |
| `example.com` | `*.com`、`*.*` | `"*.*"`、`"*.com"` |
| `a.example.com` | `*.example.com`、`*.*.com`、`*.*.*` | `"*.example.com"`、`"*.*.*"` |
| `localhost:8080` | `*:8080` | `"*:8080"` |
| `example.com:8080` | `*.com:8080`、`*.*:8080` | `"*.*:8080"`（**`"*"` 与 `"*:8080"` 都匹配不到**） |
| `127.0.0.1:8080` | `*.0.0.1:8080`、…、`*.*.*.*:8080` | `"*.*.*.*:8080"`、`"127.0.0.1:8080"` |

注意：

- `*.example.com` **不匹配** `example.com` 本身，也**不匹配** `a.b.example.com`（只顶一层标签）。
- **`Site.Host` 里写 `"*"` 不等于“任意 Host”**：它只匹配单标签主机（`localhost`、`intranet` 这类）。想覆盖多级域名要写足层数，例如同时列 `"*"`、`"*.*"`、`"*.*.*"`；带端口时还要再列 `"*:8080"`、`"*.*:8080"`…
  实践中更稳的做法是**把真实域名逐个列出**（含端口）。
- 在 80/443 上，Go 的 `r.Host` 通常**不带端口**；其它端口的 `r.Host` **一定带端口**。所以 `:8080` 监听上的站点，`Host` 必须写成 `"example.com:8080"`。
- IP 字面量同样按标签替换（`127.0.0.1:8080` 的第 4 个候选是 `*.*.*.*:8080`），所以 `"*.*.*.*:8080"` 能匹配任意 IPv4。
- 同一个 Host 绑定到多个站点时，后加载的站点覆盖先加载的（`SiteMan.Add` 语义）。
- `Host` 写 `"*.example.com:443"` 是合法的（端口会原样保留在通配模式里），但 `CONNECT` 规则的 `*.example.com:443` 不合法（见第 9 节）。
- 未被任何站点匹配到的 `Host`：连接被**直接关闭**（不发 404），日志里也没有记录。

### `Forward` 键的匹配差异（有 `*` / `*:端口` 兜底）

`Forward` 的键匹配（`server.derogatoryDomain`）在同样的标签替换之后**再多试一次 `"*"+端口`**：

```
example.com:8080    →  example.com:8080、*.com:8080、*.*:8080、*:8080
example.com         →  example.com、*.com、*.*、*
```

| 请求 Host | 可用键 |
| --- | --- |
| `example.com`（80/443，无端口） | `"*"`、`"*.*"`、`"*.com"`、`"example.com"` |
| `example.com:8080` | `"*:8080"`、`"*.*:8080"`、`"*.com:8080"`、`"example.com:8080"`（**`"*"` 不行**） |

> 这是 `Site.Host` 与 `Forward` 键最容易搞混的一处：`Forward` 里 `"*"` 能兜住所有**不带端口**的 Host，
> 带端口的必须写 `"*:8080"`；而 `Site.Host` 连这个兜底都没有。

### 错误页 `ErrorPage`

```json
"ErrorPage": { "404": "404.html", "403": "403.html", "502": "502.html", "504": "504.html" }
```

| 触发点 | 用到的根目录 | 状态码 |
| --- | --- | --- |
| 找不到文件（静态/动态分支） | 当前 `rootPath`（可能是 `Virtual` 命中的新根） | `404` |
| `Header.MIME` 值为 `""` 封禁后缀 | 同上 | `403` |
| 转发/隧道规则的代理客户端不可用 | `Directory.Root` | `502` |
| 反向代理/隧道失败（需 `Proxy.ErrorPageEnabled=true`） | `Directory.Root` | `502`/`504`/`413`/`499` |

- 值必须是**相对当前根目录**的路径：绝对路径、盘符、`..`、符号链接逃出根目录都会被拒绝，退回纯文本错误。
- 错误页文件按扩展名取 `Content-Type`（取不到用 `text/html; charset=utf-8`），并附 `X-Content-Type-Options: nosniff`。
- **动态模板报错（500）不走 `ErrorPage`**：`ServerHandlerDynamic` 直接回 `500` + 状态文本（内部明细写日志）。
- 静态分支的 403/404 由 `ServerHandlerStatic` 直接 `http.Error` 输出，**也不走 `ErrorPage`**（只有上面的 `serveHTTP` 路径才走）。

---

## 2. `Forward`（`map[host]SiteForwards`）

```json
"Forward": {
  "example.com": {
    "List": [
      { "Status": true, "Path": ["^/api/(.*)$"], "RePath": "http://127.0.0.1:8081/$1", "End": true, "Proxy": "backend" },
      { "Status": true, "Path": ["^/old/(.*)$"], "RePath": "/new/$1", "End": true },
      { "Status": true, "Path": ["^/docs/(.*)$"], "RePath": "https://docs.example.com/$1", "RedirectCode": 302, "End": true }
    ]
  },
  "*": { "PublicName": "fallback" },
  "*:8080": { "PublicName": "fallback" }
}
```

> 键的匹配规则见 [上文“`Forward` 键的匹配差异”](#forward-键的匹配差异有--端口-兜底)：
> `"*"` 只兜住**不带端口**的 Host（80/443），`"*:8080"` 兜住带 8080 端口的任意 Host。

### `SiteForwards`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `PublicName` | string | 引用 `Sites.Public.Forward[name]`，把公共规则**追加**到本组规则之后（唯一的“追加”合并语义）。 |
| `List` | `[]SiteForward` | 规则列表，**按顺序匹配**（`End` 决定是否继续）。 |

### `SiteForward`（单条规则）

| 字段 | 类型 | 默认 | 说明与注意 |
| --- | --- | --- | --- |
| `Status` | bool | **`false`** | 是否启用该规则。**必须写 `true`**，否则编译期直接跳过（日志无提示）。 |
| `Path` | []string | 空 | 匹配表达式。**不含正则元字符的字面量 = 精确全等匹配**（如 `"/b/"` 只命中 `/b/`，不命中 `/b/x`）；**含元字符的表达式 = 正则，且不自动锚定**（`"/b/.*"` 能命中 `/xx/b/x`）。想整串匹配请自己写 `^...$`。精确字面量走 O(1) 表，其余逐条正则。**空串会被当成字面量 `""`（永不命中）**；正则写错（`Compile` 失败）会让**整条规则被跳过**（日志 `进行重写URL规则编译发生错误`）。 |
| `ExcludePath` | []string | 空 | 排除表达式，**先于 `Path` 判断**，命中即不重写、继续下一条规则。语义同 `Path`（字面量精确、正则不锚定）。**空串在这里会直接让 `Compile` 报错 `空的重写表达式`**，整条规则被跳过（与 `Path` 不同）。 |
| `RePath` | string | `""` | 重写模板，支持 `$0`（整个匹配）/`$1..$n`（捕获组）/`$$`（字面 `$`）。**精确匹配（字面量）分支只替换 `$0`，不展开其它字符**；只有正则分支走 `ExpandString`。三种目标见下表。 |
| `RedirectCode` | int | `0` | 见下方“四种取值”。 |
| `End` | bool | `false` | `true` = 本条命中后**不再匹配后续规则**；文件查找仍会继续（用重写后的路径）。 |
| `Proxy` | string | `""` | 引用 `Site.Proxy[name]`。空 = 内置零配置出口；名字不存在 = 该规则无法转发（日志 + 502）。 |

### `RePath` 的三种目标

| 重写结果 | 行为 | 需要的配置 |
| --- | --- | --- |
| 站内路径 `/v1/xxx` | 内部重写，继续走静态/动态处理 | `RedirectCode: 0` |
| 绝对 URL `http://` / `https://` | **反向代理**（连接池来自 `Proxy`） | 建议显式配 `Proxy`，并调 `DataTimeout` 等 |
| `tcp://host:port` | **裸 TCP 隧道**（回 `HTTP/1.1 200 Connection Established` 后双向透传） | `Proxy` 的 `DialTimeout`/`DataTimeout`/`HalfCloseTimeout` 生效 |

补充规则（`tunnel.go` 的 `proxyRouteTarget` / `proxyTunnelTarget`）：

- 绝对 URL 若自身**没有 query**，会**追加客户端的 `RawQuery`**；`RePath` 里写死了 query 则以配置为准。`fragment` 被丢弃。
- `tcp://` 目标必须**不带路径/查询/片段**且端口 1–65535，否则不当作隧道（会走文件查找）。
- 代理转发时会剥离逐跳标头（`Connection`、`Keep-Alive`、`Upgrade`、`Te`、`Trailer` 等）。

### `RedirectCode` 的四种取值

| 取值 | 含义 |
| --- | --- |
| `0` | 不重定向：内部重写或代理（默认） |
| `300`–`399` | 用 `http.Redirect` 返回重定向（`301/302/303/307/308`），浏览器地址会变 |
| `< 0`（如 `-1`） | **切换匹配输入**：用**完整 URL**（`http://host/path?query`）去匹配 `Path`，而不是只用 `Path`。适合按 scheme/host 匹配；`RePath` 的展开结果仍按普通规则处理（含 `RedirectCode < 0` 时不会走 `http.Redirect` 分支） |
| 其它（`1`–`299`、`400`+） | **非法**：整条规则被忽略，日志打印 `转发规则 RedirectCode=... 无效，仅支持 300-399` |

### 规则顺序与命中逻辑（`server.go` 的 `serveHTTP`）

1. **静态化缓存优先**：`Dynamic.Cache && CacheStaticFileDir != ""` 且缓存文件存在、未过期 → 直接发缓存文件，**转发规则不会执行**。
2. 按 `Host` 取出规则列表（贬域名匹配），依次执行：
   - 命中 `ExcludePath` → 跳过；
   - 未命中 `Path` → 跳过；
   - `RedirectCode > 0` → `http.Redirect(rw, r, 重写结果, 码)` 并直接返回；
   - 重写结果形如 `tcp://host:port` → 隧道转发并直接返回；
   - 重写结果是 `http(s)://host...` → 反向代理并直接返回；
   - 否则把路径改成新值（并据此重新 `RootDir`），`End: true` 则跳出循环，继续找文件。
3. 查找文件（`Root`/`Virtual` + `IndexFile`），找不到 → `ErrorPage["404"]` 或 404。

> 结论：**想“先转发、失败再回源”？vweb 不支持 fallback 到静态**；命中即结束。
> 反过来，如果不想让静态化缓存抢在转发前，就不要给该站点配 `CacheStaticFileDir`。

> `Path` 的两种语义再强调一次：`"/api/"`（字面量，精确）与 `"/api/.*"`（正则，不锚定）行为完全不同。
> 生产配置建议**统一用 `^...$` 锚定的正则**，避免“以为精确、实际包含”或反之的意外。
> 但注意精确分支只替换 `$0`，需要捕获组时请确保走正则分支。

---

## 3. `Proxy`（`map[name]SiteProxy`）

一个 `SiteProxy` = 一套可复用的上游传输层（连接池）+ 一个隧道拨号器。同一站点内多条规则可以引用同一个名字。

```json
"Proxy": {
  "default": { "Protocols": ["http1", "http2"], "ResponseHeaderTimeout": 30000, "MaxIdleConnsPerHost": 32 },
  "backend": {
    "PublicName": "default",
    "Addr": "10.0.0.9:8080",
    "Host": "www.example.com",
    "Protocols": ["http1"],
    "DataTimeout": 60000,
    "XForwardedEnable": true,
    "MaxBodySize": 10485760
  },
  "grpc": { "Protocols": ["h2c"] },
  "proxy-exit": { "ProxyURL": "http://user:pass@10.0.0.1:3128" }
}
```

### 3.1 上游形态

| 字段 | 类型 | 默认 | 说明与注意 |
| --- | --- | --- | --- |
| `PublicName` | string | `""` | 引用 `Sites.Public.Proxy[name]`，本条目非零字段覆盖模板。 |
| `Addr` | string | `""` | **固定拨号地址**（`host:port`）。非空且 `ProxyURL` 为空时：所有请求都拨到这个地址（DNS/多实例都在这一层解决），URL 的 Host 语义仍按 `Host`/`HostMode` 决定。 |
| `Host` | string | `""` | **固定目标主机**（覆盖 `RePath` 里的 host，含端口）。`HostMode: target`（默认）时 Host 头也等于它；`preserve` 时仍透传客户端 Host。 |
| `Scheme` | string | `""` = 用 `RePath` 的 | 覆盖目标 scheme（转小写）。`https` + `Addr` 常用于“内网明文拨号 + TLS 到上游”。 |
| `Protocols` | []string | 空 = `http1` + `http2` | 可选 `http1`/`http2`/`h2c`/`http3`（别名 `h1`/`h2`/`h3`/`http/1.1`/`http/2`/`http/3`）。**`h2c` 必须单独占用一个代理**（明文 HTTP/2 无降级能力）；**`http3` 也必须单独**（QUIC 与 TCP 互斥）。**违反时该代理条目被跳过**（日志 `server: 代理 "x" 配置无效: ConfigSiteProxy.Protocols: ...`），引用它的规则变 502；配置本身不会被拒绝。 |

### 3.2 传输层：连接、超时（**毫秒**）

| 字段 | 类型 | `0` 的含义 | 说明 |
| --- | --- | --- | --- |
| `ProxyURL` | string | 用环境代理 | 上游出口代理。HTTP 传输层支持 `http://`、`https://`、`socks5://`、`socks5h://`；**隧道（`tcp://` 与 CONNECT）只支持 http/https/socks5/socks5h**，其它协议在建立站点时即报错（该代理条目被跳过）。 |
| `LocalAddr` | string | 不绑定 | 本地源地址，可省端口（自动补 `:0`）。多网卡出口分流时用。 |
| `DialTimeout` | int64 | HTTP 传输层 **30s**；隧道 **10s** | 拨号超时。`<0` = 不限（隧道侧）。 |
| `DataTimeout` | int64 | **5 分钟** | 隧道 / `101` 升级连接（WebSocket）的**读写空闲**超时，不是总时长。`<0` = 不限。 |
| `HalfCloseTimeout` | int64 | 取 `DataTimeout` | 半关闭后的静默收尾窗口：取 `max(DataTimeout, HalfCloseTimeout)`（`HalfCloseTimeout>0` 且更大时用它）；两者都 `<=0` 时兜底 30s。防止“客户端关了、上游还挂着”。 |
| `KeepAlive` | int64 | **30s** | TCP 保活间隔。HTTP 传输层：`>0` 用配置值，`0` 与负数都保持 30s（`newProxyDialer` 的默认）。隧道拨号器：`0` 取 30s、`<0` 为 0（关闭探测）、`>0` 用配置值。 |
| `FallbackDelay` | int64 | Go 默认 **300ms** | Happy Eyeballs（双栈回退）延时。`<=0` 时不覆盖 Go 默认。 |
| `TLSHandshakeTimeout` | int64 | **10s** | TLS 握手超时（`http.Transport` 默认值）。 |
| `TLS` | object | 系统根证书 | 上游 TLS 参数，结构同 `SitePluginTLS`（`ServerName`、`InsecureSkipVerify`、`NextProtos`、`CipherSuites`、`ClientSessionCache`、`CurvePreferences`、`RootCAs`）。`nil` 表示按 URL 主机名校验；连 `https://` 代理时若 `ServerName` 为空会用代理主机名。 |
| `DisableKeepAlives` | bool | `false` | `true` = 每条请求新建连接（上游不支持复用或调试时用）。 |
| `DisableCompression` | bool | `false` | `true` = 不向上游声明 `Accept-Encoding: gzip`，响应不透明压缩（便于大文件 Range/流式）。 |
| `MaxIdleConns` | int | `http.DefaultTransport` 的 **100** | 全局空闲连接上限。 |
| `MaxIdleConnsPerHost` | int | `http.DefaultTransport` 的 **2** | 每 host 空闲连接。**高并发代理站点务必调大**（如 32）。 |
| `MaxConnsPerHost` | int | 不限 | 每 host 总连接上限（含在用），用于给上游限流。 |
| `IdleConnTimeout` | int64 | **90s** | 空闲连接回收时间。 |
| `ResponseHeaderTimeout` | int64 | 不限 | 等上游响应头的上限。**慢接口建议显式设置**（如 30000），否则会一直挂着。 |
| `ExpectContinueTimeout` | int64 | **1s** | `Expect: 100-continue` 的等待时间。 |
| `MaxResponseHeaderBytes` | int64 | 10 MiB（`http.Transport` 默认） | 上游响应头上限，防大响应头打爆内存。`http3` 传输层只读取此字段。 |
| `ReadBufferSize` / `WriteBufferSize` | int | 4 KiB | 每连接读写缓冲（仅 http1/http2/h2c 生效）。 |
| `ForceAttemptHTTP2` | bool | `false` | 兼容字段：配了 `Protocols` 时以 `Protocols` 为准（`Protocols` 为空时等价于 http1+http2）；`Protocols` 被显式设为只有 http1 时，即使 `ForceAttemptHTTP2: true` 也不会用 h2。 |

> **`http3` 传输层只使用** `TLS`、`DisableCompression`、`MaxResponseHeaderBytes`；超时/连接池/`ProxyURL`/`Addr`/`LocalAddr` 等字段对 QUIC 不生效（QUIC 有自己的拨号与超时）。
> **`TLS.RootCAs` 文件**只支持 `.cer`（DER）/`.crt`/`.pem`，其它扩展名在建立代理时报错（该代理被跳过）。系统证书池永远是基础，配置的证书是**追加**。

### 3.3 转发策略

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `HostMode` | string | `"target"` | `target`：发往上游的 `Host` 头 = 上游主机（常规反代）。`preserve`：透传客户端 `Host`（透明网关、多租户 vhost 上游）。**非法值静默按 `target` 处理**（大小写与首尾空白不敏感，`ParseHostMode` 的错误被 `HostModeValue` 吞掉，只落回默认值）。 |
| `XForwardedEnable` | bool | **`false`** | `true` 才补 `X-Forwarded-For`（追加，不覆盖）、`X-Forwarded-Proto`、`X-Forwarded-Host`。**注意与直觉相反：默认不补**，上游拿不到真实 IP。 |
| `ErrorPageEnabled` | bool | **`false`** | `true` 时才用站点 `ErrorPage` 渲染 5xx；`false` 回纯文本（“502 Bad Gateway: ...”）。 |
| `MaxBodySize` | int64（字节） | `0` = 不限 | `>0` 时用 `http.MaxBytesReader` 限制请求体，超限返回 **413**。上传接口/开放网关建议设置。**不作用于 `101` 升级请求**（`forwardUpgrade` 在任何大小检查之前就分流了）。 |
| `ProxyConnectHeader` | map[string][]string | 空 | ① 隧道经 HTTP(S) 代理时 `CONNECT` 的附加头；② 普通转发时**覆盖**（先 `Del` 再 `Add`）同名请求头。 |

### 3.4 出口名字解析（`proxySet.resolve`）

| `Forward.List[].Proxy` | 结果 |
| --- | --- |
| `""`（空） | 内置零配置出口：`http.DefaultTransport` 克隆 + 环境代理 |
| 已配置的名字 | 该 `SiteProxy`（含 `PublicName` 继承后的结果） |
| 不存在的名字 | `nil` → 规则无法转发，记日志并回 502。**不会回落到 `default`** |

> 热重载时旧 `Transport` 只调用 `CloseIdleConnections()`，在途请求不受影响。
> 站点被删除或禁用时，其代理集合会被整体回收。

### 3.5 状态码映射（`proxy.ProxyStatus`）

| 情形 | 返回 |
| --- | --- |
| 客户端已断开（`r.Context()` 结束） | `499`（不写响应，只记日志） |
| 请求体超过 `MaxBodySize`（`http.MaxBytesError`） | `413` |
| `context.DeadlineExceeded` / `Timeout()` | `504` |
| 其它传输层错误 | `502` |

---

## 4. `Plugin`（`RPC` / `HTTP`）

```json
"Plugin": {
  "RPC": {
    "user": { "PublicName": "default", "Status": true, "Addr": "127.0.0.1:9001", "Path": "/_goRPC_", "IdeConn": 10, "MaxConn": 100 }
  },
  "HTTP": {
    "gw": { "PublicName": "default", "Status": true, "Addr": "127.0.0.1:9000", "Scheme": "http", "Host": "backend", "Timeout": 3000 }
  }
}
```

`RPC` 与 `HTTP` 共用 `SitePlugin` 结构，只有部分字段对某一侧有效。
**`Addr` 对两者都是必填**：为空时插件不会创建，日志 `server: 名称 xxx 的HTTP插件配 Addr 字段不可以为空`。

| 字段 | 类型 | 单位 | 默认 | 适用 | 说明与注意 |
| --- | --- | --- | --- | --- | --- |
| `PublicName` | string | — | `""` | 两者 | 引用 `Sites.Public.Plugin.RPC/HTTP[name]`。 |
| `Status` | bool | — | **`false`** | 两者 | 是否启用。`false` 时该插件不会被创建，`Pluginer.HTTP/RPC(name)` 返回错误；热重载会移除旧客户端。 |
| `Addr` | string | — | `""`（必填） | 两者 | **只写 `host:port`**（如 `127.0.0.1:9000`），不要写 `https://...`。HTTP：`Addr` 非空且 `ProxyURL` 为空时**定向拨号**到该地址；为空则用请求自身的 Host。RPC：必填，连接池 `Dial` 的目标。 |
| `LocalAddr` | string | — | `""` | 两者 | 本地源地址，可省端口（自动 `:0`）。两套解析逻辑都容忍 host:port / 纯 IP / 域名。 |
| `Timeout` | int64 | 毫秒 | `0` | 两者 | 拨号超时（`net.Dialer.Timeout`）；`0` 与负数都等于不设超时。 |
| `KeepAlive` | int64 | 毫秒 | `0` | 两者 | TCP 保活间隔。两套实现都按 `max(KeepAlive,0)` 转成 `net.Dialer.KeepAlive`：`0` 等于 `net.Dialer` 默认（15s），**负数被钳成 0（即默认），不能用来关闭保活**。 |
| `FallbackDelay` | int64 | 毫秒 | `0` = `net.Dialer` 默认 300ms | 两者 | 双栈回退延时。 |
| `IdeConn` | int | 条 | `0` = 不覆盖 | 两者 | **HTTP**：`Tr.MaxIdleConns`（全局空闲连接，仅 `>0` 时设置）；**RPC**：连接池 `IdleConn`（负值按 0）。 |
| `Path` | string | — | `"/_goRPC_"` | RPC | RPC 的 HTTP CONNECT 路径，缺前导 `/` 会自动补。 |
| `MaxConn` | int | 条 | `0` = 不限 | RPC | 连接池最大连接数（负值按 0）。 |
| `ProxyURL` | string | — | `""` = 环境代理 | HTTP | 支持 `http/https/socks5/socks5h`。配置后**不再定向拨号到 `Addr`**（`Tr.Proxy` 接管）。 |
| `Host` | string | — | `""` | HTTP | 请求 Host 头（同时用于补齐 URL 的 Host，仅当入站 `r.Host` 为空时）。 |
| `Scheme` | string | — | `""` | HTTP | 请求 scheme（空则按 `r.TLS` 推断）。 |
| `TLS` | object | — | `null` | HTTP | 同 3.2 的 `TLS`（`ServerName` 常需手填，因为定向拨号时 URL 主机名对不上证书）。 |
| `TLSHandshakeTimeout` | int64 | 毫秒 | `0` = 10s | HTTP | |
| `DisableKeepAlives` / `DisableCompression` | bool | — | `false` | HTTP | |
| `MaxIdleConnsPerHost` | int | 条 | `0` = 2 | HTTP | |
| `MaxConnsPerHost` | int | 条 | `0` = 不限 | HTTP | |
| `IdleConnTimeout` | int64 | 毫秒 | `0` = 90s | HTTP | |
| `ResponseHeaderTimeout` | int64 | 毫秒 | `0` = 不限 | HTTP | |
| `ExpectContinueTimeout` | int64 | 毫秒 | `0` = 1s | HTTP | |
| `ProxyConnectHeader` | map | — | 空 | HTTP | 经代理时 `CONNECT` 附加头；空值时会被清成 `nil`。 |
| `MaxResponseHeaderBytes` | int64 | 字节 | `0` = 10 MiB | HTTP | |
| `ReadBufferSize` / `WriteBufferSize` | int | 字节 | `0` = 4 KiB | HTTP | |
| `ForceAttemptHTTP2` | bool | — | `false` | HTTP | 自定义 TLS/Dial 时是否仍尝试 HTTP/2。 |

> RPC 客户端使用 **ugorji/go/codec 的 msgpack**（不是 gob）编解码：`Register()` 是空实现，
> 接口字段需要双方配置同一个 `codec.Handle`（配置层不暴露该字段，只能通过 Go 代码定制）。
> 连接池空闲/最大连接数由 `IdeConn`/`MaxConn` 决定；`Timeout`/`KeepAlive`/`FallbackDelay`/`LocalAddr` 作用于 `net.Dialer`。

### 常见错误

| 错误写法 | 后果 | 正确写法 |
| --- | --- | --- |
| `"Addr": "https://api.example.com"` | 拨号 `https://api.example.com` → 失败 | `"Addr": "api.example.com:443", "Scheme": "https"` |
| 没写 `"Status": true` | 插件不创建，`Pluginer.HTTP("gw")` 报错 | 显式 `true` |
| `"Addr": ""` | 插件被跳过并打日志 | 填 `host:port` |
| RPC 用 `"Path": "rpc"` | 自动补 `/` → `"/rpc"`（可用） | 建议直接写 `"/rpc"` |
| `TLS.ServerName` 留空 + `Addr` 是内网 IP | 证书校验失败 | 填上游域名 |

---

## 5. `Dynamic`（`SiteDynamic`）

```json
"Dynamic": {
  "PublicName": "default",
  "Ext": [".go", ".md"],
  "Cache": true,
  "CacheParseTimeout": 60,
  "CacheStaticFileDir": "public",
  "CacheStaticTimeout": 300
}
```

| 字段 | 类型 | 单位 | 默认 | 说明与注意 |
| --- | --- | --- | --- | --- |
| `PublicName` | string | — | `""` | 引用 `Sites.Public.Dynamic[name]`。 |
| `Ext` | []string | — | 空 = 无动态文件 | 动态文件后缀。**不带点会自动补**（`"go"` → `".go"`），大小写不敏感；空串保留“匹配无扩展名文件”的含义。命中后缀的文件交给动态引擎，否则按静态文件下发。**注意：引擎由文件首行 `// 引擎名` 决定，与后缀无关**（见 [dynamic.md](dynamic.md)）。 |
| `Cache` | bool | — | `false` | 是否**缓存已解析的模板执行器**（不是缓存输出）。`false` = 每次请求重新解析、请求结束即 `Close`（慢，且对解释器压力大）。 |
| `CacheParseTimeout` | int64 | **秒** | `0` = 永不过期 | 缓存执行器的存活时间；每次命中会续期（剩余不足半期时重登记 TTL）。`0` 表示不登记 TTL（只有文件变化/配置重载/进程退出才释放）。 |
| `CacheStaticFileDir` | string | — | `""` = 关闭 | 静态化缓存目录（把动态渲染结果落盘后直接当静态文件发）。**相对路径相对站点 `Root`**（内部先 `path.Join("/", dir, 请求路径)` 再用 `Directory.RootDir` 解析，因此也会受 `Virtual` 影响），不是进程工作目录。**只有 `Cache: true` 时才会读取**。 |
| `CacheStaticTimeout` | int64 | **秒** | `0` = 永不过期 | 缓存文件有效期（按文件 `mtime` 判断）。`<0` 也按不过期处理。 |

> 静态化缓存的详细流程、`Dot.SaveStatic` 的语义与限制见 [dynamic.md](dynamic.md)。

---

## 6. `Directory`（`SiteDirectory`）

| 字段 | 类型 | 默认 | 说明与注意 |
| --- | --- | --- | --- |
| `Root` | string | `""` = `.` | 站点根目录。相对路径相对**进程工作目录**（`-RootDir`）。所有页面路径、`ErrorPage`（多数情况）、`Dot.SaveStatic` 都基于它。 |
| `Virtual` | []string | 空 | 虚目录列表。**每一项是“文件系统路径”，不是 URL 前缀**：取它的**最后一段**与请求路径的**首段**比较，命中就把根目录换成**该路径的父目录**。 |

`Virtual` 的语义容易被误读，按下面的写法理解最清楚：

```json
"Directory": { "Root": "/srv/site", "Virtual": ["/srv/site-files/static", "/data/uploads"] }
```

| 请求 | 实际根目录 | 最终文件 |
| --- | --- | --- |
| `/index.html` | `/srv/site` | `/srv/site/index.html` |
| `/static/app.css` | `/srv/site-files` | `/srv/site-files/static/app.css` |
| `/uploads/a.png` | `/data` | `/data/uploads/a.png` |
| `/staticx/a.css` | `/srv/site` | 未命中（比较的是**首段整体**，`staticx` ≠ `static`） |

要点：

- 键定的是“最后一段”，所以 `"/srv/site-files/static"` 的 `/static/...` 会去 `/srv/site-files`。
- 命中规则**按 `Virtual` 列表顺序，首个命中生效**。
- **不要只写 URL 前缀**（`"Virtual": ["/static/"]`）：它的最后一段是 `static`，父目录是 `/`，
  于是 `/static/x` 会在**文件系统根**找 `static/x` —— 这是最常见的配置事故。
- 末尾分隔符会被裁掉；空项（`""`）被忽略。
- 路径安全由 `resolvePagePath` / `isLocalPath` / 符号链接校验兜底，越界一律拒绝。
- 注意 `serveHTTP` 转发重写路径后会**重新调用 `RootDir(新路径)`**，因此重写到 `/static/x` 也会走 `Virtual`。

---

## 7. `Header`（`SiteHeader` / `SiteHeaderType`）

```json
"Header": {
  "PublicName": "default",
  "Static":  { ".html": { "Header": { "Cache-Control": ["public, max-age=3600"] }, "PageExpired": 3600 } },
  "Dynamic": { ".go":   { "Header": { "X-Render": ["dynamic"] } } },
  "MIME":    { ".webp": "image/webp", ".bak": "" }
}
```

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `PublicName` | string | 引用 `Sites.Public.Header[name]`。 |
| `Static` | map[ext]SiteHeaderType | 静态文件的响应头。键是**带点的小写后缀**（`.css`）或 `"*"`（兜底，仅在后缀未命中时使用；**精确命中时不会叠加 `*`**）。 |
| `Dynamic` | map[ext]SiteHeaderType | 动态文件的响应头，键同上。 |
| `MIME` | map[ext]string | 后缀 → `Content-Type`。键必须带点且小写（服务端用 `path.Ext` + `ToLower` 查找）。**值为 `""` 表示封禁该后缀**（返回 403）。未配置的后缀回退 `mime.TypeByExtension`，仍为空则静态用 `application/octet-stream`、动态用 `text/html; charset=utf-8`。 |

`SiteHeaderType`：

| 字段 | 类型 | 单位 | 默认 | 说明 |
| --- | --- | --- | --- | --- |
| `Header` | map[string][]string | — | 空 | 直接写入响应头：先 `Del` 再逐个 `Add`（覆盖服务端已写的值，例如 `Content-Type`）。注意每次命中的 `*` 分支**只取一个** `SiteHeaderType`。 |
| `PageExpired` | int64 | **秒** | `0` = 不写 max-age | `>0` 时设置 `Cache-Control: public, max-age=N` 与 `Expires`（仅静态分支生效）。`0` 时**不会**用 `no-cache` 覆盖你已写在 `Header` 里的 `Cache-Control`；若 `Header` 也没写，则补 `Cache-Control: no-cache`（来自 `ServerHandlerStatic` 实现）。**动态分支不读 `PageExpired`**。 |

补充：

- 服务端固定写入 `Server: Server/v3`（`server.Version`）。
- 静态响应还会带 `Date`、`Last-Modified`、`ETag`、`Accept-Ranges: bytes`，并支持 `If-None-Match`/`If-Modified-Since` 304 与 Range/416。
- 静态文件存在性检查**早于** `MIME` 封禁判断：被封禁的后缀如果文件不存在，返回的是 404 而不是 403。

---

## 8. `Session`（`SiteSession`）

```json
"Session": { "PublicName": "default", "Name": "SID", "Expired": 1200, "Size": 64, "Salt": "随机串" }
```

| 字段 | 类型 | 单位 | 默认 | 说明与注意 |
| --- | --- | --- | --- | --- |
| `PublicName` | string | — | `""` | 引用 `Sites.Public.Session[name]`。 |
| `Name` | string | — | `"VID"` | Cookie 名。**改名等于所有人重新登录**（旧 Cookie 被忽略）。非法 Cookie 名会导致写不出 `Set-Cookie`。 |
| `Expired` | int64 | **秒** | `0` 或负 = **20 分钟** | 空闲过期（每次访问续期）。想“永不过期”请给一个很大的秒数（例如 `315360000`），**`0` 不是不过期**。过期由 `SitePool` 每秒一次的 ticker 扫描回收（`CheckDeadAll`），`Get` 时也会即时判定。 |
| `Size` | int | 字节 | `0` 或负 = `64` | 会话 ID 长度。ID 由 `crypto/rand` 生成随机字节后映射到 64 字符表（`A-Za-z0-9._`）。值越大 Cookie 越大（每个请求都带）。 |
| `Salt` | string | — | `""` | 与随机字节**逐字节异或**后映射字符表（不是追加进去）。**改动只影响之后新生成的 ID**，已下发的 Cookie 在下一次进程重启/会话过期前仍然可用。 |

Cookie 属性固定为 `Path=/`、`HttpOnly` + `SameSite=Lax`，HTTPS 请求下自动加 `Secure`；**始终是会话 Cookie（无 Max-Age/Expires）**，
浏览器关闭即丢，但服务端会话在 `Expired` 前仍保留。
会话全部保存在进程内存，**进程重启即全部清空**。

---

## 9. `Connect`（`Sites.Public.Connect`，组级）

把 vweb 当成 **HTTP CONNECT 隧道网关**（例如给浏览器做代理出口）。

```json
"Connect": [{
  "Status": true,
  "Proxy": "exit",
  "Allow": ["*:443", "*.example.com", "10.0.0.0/8"],
  "Deny": ["169.254.169.254:80"],
  "ClientAllow": ["10.0.0.0/8", "192.168.*.*"],
  "ClientDeny": ["10.1.2.3"],
  "ClientIPHeader": ["CF-Connecting-IP"]
}]
```

| 字段 | 类型 | 默认 | 说明与注意 |
| --- | --- | --- | --- |
| `Status` | bool | **`false`** | `false` 时该条目**不会放行任何目标**（`AllowTarget` 直接返回 false），但客户端链仍会被评估（`AllowClient` 与 `Status` 无关）。因此：配了 `Connect` 但全部 `Status: false` → 返回 `403 CONNECT target not allowed`；客户端被 `ClientDeny`/`ClientAllow` 拒绝 → `403 CONNECT client not allowed`。**`501 CONNECT not supported` 只出现在“从未加载过配置”（`Group.Start` 时 `config == nil`）的情况**，配置里不写 `Connect` 段得到的是 `403`。 |
| `Proxy` | string | `""` | 用于拨号的**公共** `Proxy` 条目名。**必须在 `Sites.Public.Proxy` 中显式配置同名的条目**；实际是以 `strings.TrimSpace(Proxy)` 查找，写空会被当成查找名为 `""` 的条目 → 加载期直接报错。不提供“隐式默认出口”，避免绕过白名单。 |
| `Allow` | []string | 空 = **全部拒绝** | **目标**白名单。空数组不是“放行”，而是“谁都不许”。 |
| `Deny` | []string | 空 | **目标**黑名单，**优先于 `Allow`**。 |
| `ClientAllow` | []string | 空 = **不限制** | **客户端 IP** 白名单。注意与 `Allow` 相反：空 = 放行所有来源。非空时来源必须在其中。 |
| `ClientDeny` | []string | 空 | **客户端 IP** 黑名单，**优先于 `ClientAllow`**。 |
| `ClientIPHeader` | []string | 空 = 只看 `RemoteAddr` | 可选。按顺序从这些请求头取真实客户端 IP（如 `CF-Connecting-IP`、`X-Real-IP`、`X-Forwarded-For`），多段列表取**最靠后**可解析的一段。**请求头可被伪造**：只有在本服务前面确实有会覆盖该头的可信代理时才配置，否则客户端能伪造它绕过客户端规则。 |

**多条 `Connect` 条目是“并集”**：逐条判断，任一条目同时放行客户端与目标就建隧道。

**两条链是独立的**：`ClientAllow/ClientDeny` 决定“**谁能来连**”，`Allow/Deny` 决定“**可以去哪里**”，
两者都放行才建隧道。被客户端规则拒绝时返回 `403 CONNECT client not allowed`（日志里会记来源地址），
被目标规则拒绝时返回 `403 CONNECT target not allowed`；`CONNECT` 的 authority 解析不出 host:port 时返回 `400 invalid CONNECT target`。
隧道拨号失败返回 `502`（或 `504`），拨号用的是该 `Proxy` 条目的 `DialTimeout`。

### 目标规则语法（加载期校验，非法即拒绝整份配置）

| 写法 | 含义 |
| --- | --- |
| `*` 或 `*.*` | 任意主机、**任意端口** |
| `*:443` | 任意主机、**指定端口** |
| `example.com` / `example.com:443` | 指定主机（可带端口） |
| `*.example.com` | 子域通配，**不带端口 → 匹配该域下任意端口**；也**不含**裸域 `example.com` |
| `10.0.0.0/8` | CIDR（IPv4/IPv6） |
| `10.0.0.1` / `::1` / `[::1]` | IP 字面量 |

> **`*.example.com:443` 是非法写法！** 通配子域分支只接受纯域名后缀（`validHostname`），
> 带上 `:443` 会让整份配置在加载期被拒绝：
> `SiteConnect 规则 "*.example.com:443" 非法: 通配子域后缀无效: ".example.com:443"`。
> 需要“只放行 443”时写成两条：`*.example.com` + 依赖 `Deny` 收口，或用 `*:443` 配合 `Deny` 排除其它主机。

### 客户端 IP 规则语法（`ClientAllow`/`ClientDeny`，同样加载期校验）

| 写法 | 含义 |
| --- | --- |
| `*` | 任意来源（等价于不限制） |
| `127.0.0.1` / `::1` / `[::1]` | 单个 IP 字面量 |
| `10.0.0.0/8` / `2001:db8::/32` | CIDR 前缀（IPv4/IPv6，地址族不跨用） |
| `10.0.0.0/255.0.0.0` / `2001:db8::/ffff:ffff::` | 点分 / 十六进制**掩码**写法（掩码必须连续） |
| `192.168.*.*` / `10.*.*.*` / `192.168.1.*` | **通配符**，必须写满 IPv4 四段，每段为 `*` 或 0-255 |
| `10.0.0.1-10.0.0.50` | **区间**，两端必须同族且起点不大于终点 |

- 端口只出现在 `RemoteAddr` 里，规则**不写端口**（写 `10.0.0.1:443` 会被判为非法规则）。
- 客户端 IP 默认取自连接的对端地址（`RemoteAddr`）；只有在 `ClientIPHeader` 中显式声明时，
  才改从请求头取值（`X-Forwarded-For` 这类多段头取最靠后的一段）。
- 配了客户端规则但取不到客户端 IP（如空 `RemoteAddr`）时按**拒绝**处理（fail-closed）。
- 报错样例：`SiteConnect 客户端规则 "192.168.*" 非法: 通配符需写满 IPv4 四段（如 192.168.*.*）: "192.168.*"`。

> `CONNECT` 的 `Host` 是隧道目标而非 vhost，因此该配置挂在**公共层**，无法按站点区分。
> 隧道内的字节流不透传 HTTP，`Proxy.MaxBodySize`、`Header`、`ErrorPage` 等都不适用；只有 `Proxy.DialTimeout`/`DataTimeout`/`HalfCloseTimeout`/`ProxyURL`/`LocalAddr`/`KeepAlive`/`FallbackDelay`/`ProxyConnectHeader`/`TLS`（连 https 代理）生效。
> 客户端发 `CONNECT host:port` 而目标 URL 路径非空的（不符合 RFC 的写法）不会进入网关，而是按普通请求走站点匹配。

---

## 10. 组合示例

### 10.1 站点反代到本机服务（最常用）

```json
{
  "Identity": "app",
  "Host": ["app.example.com"],
  "Proxy": {
    "backend": { "Protocols": ["http1"], "DataTimeout": 60000, "MaxIdleConnsPerHost": 32, "XForwardedEnable": true }
  },
  "Forward": {
    "app.example.com": {
      "List": [
        { "Status": true, "Path": ["^/api/(.*)$"], "RePath": "http://127.0.0.1:8081/$1", "End": true, "Proxy": "backend" }
      ]
    }
  },
  "Directory": { "Root": "wwwroot" },
  "IndexFile": ["index.html"]
}
```

### 10.2 gRPC（h2c）上游

```json
"Proxy": { "grpc": { "Protocols": ["h2c"], "ResponseHeaderTimeout": 0, "DataTimeout": -1 } }
```

> `h2c` 必须独占一个条目；`http1`/`http2` 不能同时出现。

### 10.3 WebSocket 反向代理

```json
"Proxy": {
  "ws": {
    "Protocols": ["http1"],
    "DataTimeout": 300000,
    "HalfCloseTimeout": 30000,
    "DisableCompression": true
  }
}
```

> `Upgrade` 请求在收到 `101` 后自动 Hijack 并双向透传；`DisableCompression` 避免上游对帧做压缩干扰调试。

### 10.4 纯 TCP 隧道（数据库 / SSH）

```json
"Forward": {
  "tcp.example.com": {
    "List": [{ "Status": true, "Path": ["^/db/(.*)$"], "RePath": "tcp://10.0.0.5:3306", "End": true, "Proxy": "tunnel" }]
  }
}
```

> 客户端只要 `GET /db/...`，服务端回 `HTTP/1.1 200 Connection Established` 后就是裸字节。

### 10.5 带反向代理的 CONNECT 网关

```json
{
  "Servers": { "Listen": { ":3128": { "Status": true } } },
  "Sites": {
    "Public": {
      "Proxy": { "exit": { "ProxyURL": "http://user:pass@10.0.0.1:3128", "DialTimeout": 5000 } },
      "Connect": [{ "Status": true, "Proxy": "exit", "Allow": ["*:443"], "ClientAllow": ["10.0.0.0/8"] }]
    }
  }
}
```

> 注意 `Proxy` 必须写在 `Sites.Public.Proxy`（站点级 `Proxy` 不会被 CONNECT 网关看到）。
