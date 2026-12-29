# 配置总纲：加载、合并、引用与热重载

本文说明 vweb 配置文件**如何被读取、如何被合并、哪些写法会静默失效**。逐字段的默认值与单位请看
[config-servers.md](config-servers.md) 与 [config-sites.md](config-sites.md)，启动参数与 Go 侧运行时选项请看
[runtime.md](runtime.md)，动态模板/静态化请看 [dynamic.md](dynamic.md)，完整示例请看
[config-json.md](config-json.md) / [config-yaml.md](config-yaml.md) / [config-toml.md](config-toml.md)。

---

## 1. 配置文件与加载流程

### 1.1 支持的文件

| 后缀 | 主配置 | 站点子配置 | 监听子配置 | 解码器 |
| --- | --- | --- | --- | --- |
| `.json` | ✅ | `*.site.json` | `*.listen.json` | `encoding/json` |
| `.toml` | ✅ | `*.site.toml` | `*.listen.toml` | `pelletier/go-toml/v2` |
| `.yaml` / `.yml` | ✅ | `*.site.yaml`、`*.site.yml` | `*.listen.yaml`、`*.listen.yml` | `goccy/go-yaml` |

未知后缀会按 JSON 解析（`decodeByExt` 的默认分支），但主配置没有后缀会直接报错 `unknown extension`。
子配置文件名的判断是**大小写不敏感**的后缀匹配（`isSubConfigName`）。

### 1.2 `ParseFiles`（程序实际使用的入口）

```go
var conf config.Config
err := conf.ParseFiles("config.json") // 主配置 + 同目录下所有子配置
```

1. 解析主配置到**临时对象**（`next`）；
2. 扫描主配置**所在目录**（不递归），把所有匹配 `isSubConfigName` 的文件按**文件名排序**依次加载合并；
3. 再校验 `Sites.Public.Connect` 的规则语法；
4. 全部成功后，才把 `Servers`、`Sites` 一次性替换进 `conf`。

由此得到三条重要结论：

- **事务性**：任一文件解析失败或 `Connect` 规则校验失败，`Config` 保持原样（不会出现“半个新配置”）。热重载失败时旧配置继续服务。
- **删除即生效**：因为每次都从主配置重建，子配置被删除后不会残留在内存里。
- **解析阶段只校验 `Connect`**：`Identity` 唯一性、`Connect.Proxy` 是否显式配置等校验发生在 `Group.UpdateConfig`（`server.go` 的 `updateConfigLocked` / `updateConfigSites`），见 5.1。

### 1.3 子配置的合并语义

| 文件 | 顶层结构 | 合并方式 |
| --- | --- | --- |
| `*.site.json` / `*.site.yaml` / `*.site.yml` | `[]Site`（顶层数组） | 按 `Site.Identity` **同名替换、异名追加** |
| `*.site.toml` | `[[Site]]`（TOML 无法表达顶层数组，用数组表包裹一层） | 同上 |
| `*.listen.json` / `*.listen.yaml` / `*.listen.yml` / `*.listen.toml` | `map[string]Listen`（键 = `IP:端口`） | `maps.Copy`，**同名覆盖** |

> 子配置里只需要写“要覆盖/新增的那几项”。`Site` 是**整条替换**（不是字段级合并），所以子配置里的站点要写全 —— 或者用 `PublicName` 引用公共模板（见第 3 节）。
> `.listen.*` 里“同名覆盖”是**整条 `Listen` 覆盖**，`CC`/`CS` 也一起被替换。

### 1.4 严格解码只出现在少数入口

| 入口 | 未知字段 |
| --- | --- |
| `ParseFile` / `ParseFiles` / `ParseReader`（主流程） | **静默忽略** |
| `ParseReaderTOML` / `ParseReaderYAML` | **报错**（`DisallowUnknownFields`） |

也就是说：通过配置文件启动时，**字段名拼错不会报错，只是不生效**。排查“配置写了没用”时，第一件事是拿字段名和 [config-servers.md](config-servers.md) / [config-sites.md](config-sites.md) 逐字核对（大小写与示例保持一致最安全），同时注意第 6 节列出的旧版遗留字段。

---

## 2. `Servers`：监听、连接、服务器参数

```
Servers
├── Public
│   ├── CC map[string]Conn     ← 连接（TCP 选项）模板，供 Listen.CC.PublicName 引用
│   └── CS map[string]Server   ← http.Server 模板，供 Listen.CS.PublicName 引用
└── Listen map[string]Listen   ← 键 = 监听地址 "IP:端口"，如 ":8080"、"[::1]:443"
```

合并规则（`updateConfigServers`）：

```
Listen.CC.PublicName ──▶ Servers.Public.CC[name]
Listen.CS.PublicName ──▶ Servers.Public.CS[name]

最终值 = 公共条目为底，Listen 内的非零字段覆盖
```

**只有 `Status: true` 的 `Listen` 条目才会做上面这步合并**；`Status: false` 的条目直接跳过合并（并且若该地址正在监听会被停掉）。所以“写错 `Status`”时连公共模板都不会套上去。

**引用失败的表现**：`PublicName` 写了但公共里没有这个名字，日志会打印
`server: <addr> 地址的私有CC与公共CC合并失败`（CS 同理），随后使用 Listen 内的字段（可能全是零值）。

**`TLS` 的特例**：只有 `Listen.CS.TLS` 为 `null` / 空结构时，才会跳过覆盖而继续使用公共 TLS。
换句话说**你无法用空 TLS 关掉公共条目里的证书** —— 想要明文监听，就不要引用带 TLS 的公共 `CS`。

`Listen` 每个地址的四种归宿（热重载时）：

| 情况 | 行为 |
| --- | --- |
| `Status: false` 或已从配置移除 | 停止监听（`ShutdownConn=true` 时优雅停机，最长等 30s） |
| 新地址 | 新建监听并启动 |
| 已存在且 `CC`/`CS`（合并后的最终值）有变化 | **重启该监听**（先算新配置 → 停旧 → 绑新） |
| 已存在且配置未变 | 什么都不做，**不会断开现有连接** |

> 重启监听时若“新配置无效”（例如证书加载失败），`restartServer` 会打印日志并**保留旧监听继续服务**；
> 全新地址若无效则只打印 `启动监听失败`，该地址不可用 —— 但都不影响其它地址与站点。

---

## 3. `Sites`：公共模板与引用

```
Sites
├── Public
│   ├── Header   map[string]SiteHeader
│   ├── Session  map[string]SiteSession
│   ├── Dynamic  map[string]SiteDynamic
│   ├── Forward  map[string]SiteForwards
│   ├── Proxy    map[string]SiteProxy
│   ├── Plugin   { RPC: map[string]SitePlugin, HTTP: map[string]SitePlugin }
│   └── Connect  []SiteConnect          ← 组级 CONNECT 隧道网关（无引用名，直接生效）
└── Site []Site                          ← 站点列表
```

引用关系（`server.go` 的 `updateConfigSites`）：

```
Site.Session.PublicName              ──▶ Sites.Public.Session[name]
Site.Header.PublicName               ──▶ Sites.Public.Header[name]
Site.Dynamic.PublicName              ──▶ Sites.Public.Dynamic[name]
Site.Proxy[任意名].PublicName         ──▶ Sites.Public.Proxy[name]
Site.Plugin.RPC[任意名].PublicName    ──▶ Sites.Public.Plugin.RPC[name]
Site.Plugin.HTTP[任意名].PublicName   ──▶ Sites.Public.Plugin.HTTP[name]
Site.Forward[host].PublicName        ──▶ Sites.Public.Forward[name]
Site.Forward[host].List[].Proxy      ──▶ Site.Proxy[名字]（空 = 内置默认出口）
Sites.Public.Connect.Proxy           ──▶ Sites.Public.Proxy[名字]（必须显式存在）
```

两条引用规则要记牢：

- **不写 `PublicName` 就完全不引用**：公共模板不会自动套到站点上，只是躺在那里等被引用。
- **`PublicName` 找不到名字只打日志**（`server: <Identity> 站点的私有X与公共X合并失败` / `... Proxy <name> 合并失败`），站点继续按自身字段生效，不会拒绝配置。

### 3.1 合并语义：**公共为底，站点非零字段覆盖**

除 `Forward` 外，所有 `Config*` 合并函数都是这个规则（`publicCopy` + `configExclude`）：

```
结果 = 公共条目的全部字段
      然后逐个字段：站点里“非零值”才覆盖
```

**这意味着你无法用 `0` / `false` / `""` 去覆盖公共条目里的非零值。** 例如：

```json
{
  "Sites": {
    "Public": {
      "Session": { "long": { "Expired": 86400, "Size": 128 } }
    },
    "Site": [
      {
        "Status": true,
        "Identity": "a",
        "Session": { "PublicName": "long", "Expired": 600 }
      },
      {
        "Status": true,
        "Identity": "b",
        "Session": { "PublicName": "long", "Size": 0 }
      }
    ]
  }
}
```

| 站点 | 写法 | 结果 |
| --- | --- | --- |
| `a` | `{ "PublicName": "long", "Expired": 600 }` | ✅ `Expired=600` 生效（非零） |
| `b` | `{ "PublicName": "long", "Size": 0 }` | ❌ `Size` 仍是 `128`（`0` 被视为“没配”） |

要“缩小/关闭某个公共值”，只能**另建一个公共条目**，或者**不引用公共、把站点侧写全**。

### 3.2 `Forward` 是唯一的“追加”语义

`Site.Forward[host].List` 的合并是**追加**：站点自己的规则在前，公共模板的规则**追加在后面**。
所以把公共规则当作“兜底规则”时，站点规则必须写 `End: true` 或更具体的 `Path`，否则站点规则命中后仍会继续尝试公共规则。
（`End: true` 表示命中后不再尝试后续规则，但**仍会继续按新路径查找静态/动态文件**。）

### 3.3 `Sites.Public.Proxy` 不会自动成为站点出口

公共 `Proxy` 有两个用途：

1. 供 `Site.Proxy[name].PublicName` 引用（继承为模板）；
2. 供 **CONNECT 网关**（`Sites.Public.Connect.Proxy`）使用（Group 级默认代理集合就是由它构建的）。

站点如果没有配置 `Proxy`，`Forward.List[].Proxy` 为空时用的是**内置零配置出口**（等价于空的 `SiteProxy`：
`http.DefaultTransport` 的克隆 + 环境代理 `HTTP_PROXY/HTTPS_PROXY/NO_PROXY`），**不是** `Sites.Public.Proxy`。

---

## 4. 字段取值约定

### 4.1 时间单位

见 [readme.md 的速查表](readme.md#单位与默认值速查最容易踩错的地方)。一句话记忆：

- `Servers`（CC/CS）、`Plugin`、`Proxy` 的时间 = **毫秒**；
- 会话、动态缓存、页面过期 = **秒**；
- `Conn.Linger` = **秒**。

### 4.2 `0` 到底代表什么

| 字段 | `0` 的含义 |
| --- | --- |
| `Server.ReadTimeout` / `WriteTimeout` / `ReadHeaderTimeout` | 不限（Go 语义） |
| `Server.IdleTimeout` | 取 `ReadTimeout`（Go 语义） |
| `Server.MaxHeaderBytes` | `http.DefaultMaxHeaderBytes`（1 MiB） |
| `Server.TLS.MinVersion` | Go 默认（最低 TLS 1.2）；`MaxVersion` 为 0 时在“引用公共 CS”路径会被补成 TLS 1.3 |
| `Conn.KeepAlivePeriod`、`ReadBuffer`、`WriteBuffer` | 不设置，用系统默认 |
| `Conn.Linger` | 不设置（与“未配置”无法区分，因此无法用 0 表达“立刻 RST”） |
| `SiteSession.Expired` | 默认 20 分钟 |
| `SiteSession.Size` | 默认 64 |
| `SiteDynamic.CacheParseTimeout` | 模板缓存**永不过期** |
| `SiteDynamic.CacheStaticTimeout` | 静态化缓存文件**永不过期** |
| `SiteHeaderType.PageExpired` | 不写 `max-age`；若 `Header` 里也没写 `Cache-Control`，静态分支会**补 `Cache-Control: no-cache`** |
| `SiteProxy.DialTimeout` | HTTP 传输层 30s；隧道 10s |
| `SiteProxy.DataTimeout` | 5 分钟；`<0` 才是不限 |
| `SiteProxy.HalfCloseTimeout` | 沿用 `DataTimeout`（两者都 `<=0` 时兜底 30s） |
| `SiteProxy.KeepAlive` | 30s（HTTP 传输层）；隧道拨号器 `0`=30s、`<0`=关闭 |
| `SiteProxy.FallbackDelay` | Go 默认 300ms |
| `SiteProxy.TLSHandshakeTimeout` | 10s（`http.DefaultTransport`） |
| `SiteProxy.IdleConnTimeout` | 90s |
| `SiteProxy.ExpectContinueTimeout` | 1s |
| `SiteProxy.MaxIdleConns` / `MaxIdleConnsPerHost` | 100 / 2 |
| `SiteProxy.MaxResponseHeaderBytes` | Go 默认 10 MiB |
| `SiteProxy.ReadBufferSize` / `WriteBufferSize` | 4 KiB |
| `SiteProxy.MaxConnsPerHost` / `MaxBodySize` / `ResponseHeaderTimeout` | 不限 |
| `SiteProxy.HostMode` | `target` |
| `SitePlugin.Timeout` | 不设超时 |
| `SitePlugin.KeepAlive` / `FallbackDelay` | Go 默认 15s / 300ms |
| `SitePlugin.TLSHandshakeTimeout` / `IdleConnTimeout` / `ExpectContinueTimeout` | 10s / 90s / 1s |
| `SitePlugin.MaxIdleConnsPerHost` / `MaxConnsPerHost` | 2 / 不限 |
| `SitePlugin.MaxResponseHeaderBytes` / `ReadBufferSize` / `WriteBufferSize` | 10 MiB / 4 KiB / 4 KiB |

### 4.3 布尔字段

大量布尔字段是“反向开关”，并且**默认 `false` 表示功能关闭**：

| 字段 | 默认行为 |
| --- | --- |
| `Listen.Status` / `Site.Status` / `SitePlugin.Status` / `SiteForward.Status` / `SiteConnect.Status` | `false` = 不启用 || `Conn.DisableKeepAlive` | `false` = 启用 TCP keepalive |
| `Conn.Delay` | `false` = 关闭 Nagle（`NoDelay`），符合 Web 场景 |
| `Server.DisableKeepAlives` | `false` = 启用 keep-alive |
| `Server.ShutdownConn` | `false` = 停机时直接断开连接 |
| `Server.DisableGeneralOptionsHandler` | `false` = 库直接回 `OPTIONS *` 200 |
| `ServerTLS.SessionTicketsDisabled` / `DynamicRecordSizingDisabled` | `false` |
| `SiteDynamic.Cache` | `false` = 每次请求重新解析模板 |
| `SiteProxy.DisableKeepAlives` / `DisableCompression` / `ForceAttemptHTTP2` | `false` |
| `SiteProxy.XForwardedEnable` | `false` = **不**补 `X-Forwarded-*` |
| `SiteProxy.ErrorPageEnabled` | `false` = 失败时**不**用站点错误页（回纯文本） |
| `SitePlugin.DisableKeepAlives` / `DisableCompression` / `ForceAttemptHTTP2` | `false` |
| `SitePluginTLS.InsecureSkipVerify` | `false` = 正常校验上游证书 |
| `SiteConnect.Status` | `false` = 拒绝所有 `CONNECT` |
| `SiteConnect.ClientAllow` / `ClientDeny` | 空 = **不限制**客户端来源（与目标 `Allow` 的“空即全拒”相反） |

`ServerTLS.ClientCAs` 不是布尔字段，但有“自动提权”行为：**至少成功加载 1 张**客户端 CA 时会把 `ClientAuth` 提升为
`RequireAndVerifyClientCert`（即开启 mTLS）；一张都没加载成功则保持“不要求客户端证书”。

---

## 5. 热重载

`cmd/main` 用 `fsnotify` 监听配置目录，只有**主配置文件名**或**子配置后缀**命中的 `Create|Write|Remove|Rename` 事件才会触发重载
（目录里随便放个 `a.json` 不会覆盖配置）。自定义集成时用：

```go
ok, err := group.LoadConfigFile("config.json") // 按 mtime 判断是否变化，变了才重载
err = group.UpdateConfig(&conf)               // 直接生效（不比较 mtime）
```

重载会发生什么：

| 目标 | 行为 |
| --- | --- |
| `Listen` 配置变化 | 重启该地址的监听（在途连接按 `ShutdownConn` 决定是否优雅关闭） |
| 站点新增/修改 | 重建该站点的配置快照、转发表、代理集合；旧 Transport 只回收空闲连接 |
| 站点删除 | 从 `SitePool`/`SiteMan` 移除，关闭插件、动态模板缓存，`Free` 会话（等待 `Defer`，最长 3s） |
| `Directory` / `Dynamic` 变化 | 关闭该站点的动态模板缓存（重新解析） |
| 插件配置变化 | HTTP 客户端每次重建；RPC 客户端配置未变（`reflect.DeepEqual`）时复用连接池，变了才新建 |
| `Sites.Public.Connect` 非法或 `Connect.Proxy` 未显式配置 | **整次更新被拒绝**，旧配置继续服务 |

重载失败不会中断服务：`UpdateConfig` 返回错误时调用方（`cmd/main`）只打日志。

### 5.1 校验与失败粒度（按实际代码）

| 校验 | 发生时机 | 失败后果 | 报错样例 |
| --- | --- | --- | --- |
| `Connect.Allow/Deny` 规则语法 | `ParseFiles` / `ParseReader` / `UpdateConfig` | **整次更新被拒绝**，旧配置继续 | `SiteConnect 规则 "10.0.0.0/33" 非法: CIDR 无效…` |
| `Connect.ClientAllow/ClientDeny` 规则语法 | 同上 | **整次更新被拒绝** | `SiteConnect 客户端规则 "192.168.*" 非法: 通配符需写满 IPv4 四段（如 192.168.*.*）…` |
| `Connect.ClientIPHeader` 含空请求头名 | 同上 | **整次更新被拒绝** | `SiteConnect.ClientIPHeader 含空请求头名` |
| `Connect.Status=true` 但 `Connect.Proxy` 未在 `Sites.Public.Proxy` 中显式配置 | `UpdateConfig`（`updateConfigLocked`） | **整次更新被拒绝**，旧配置继续 | `Sites.Public.Connect.Proxy "v4" 未在 Sites.Public.Proxy 中显式配置…` |
| `Identity` 为空 / 重复 | `UpdateConfig` → `updateConfigSites` | 返回错误并打日志（`cmd/main` 只记录）；**注意**：此时 `Servers` 的更新仍会执行，站点部分不应用 | `配置中出现站点惟一名(Identity)为 "", 需要设定一个名称。` |
| 站点 `TLS` 证书加载失败 / 配了证书但一张都没成功 | 监听准备阶段（`prepareServer` → `ConfigServer` → `configTLSFile`） | 只影响该监听：新地址打印“启动监听失败”；重启时保留旧监听 | `解析服务端证书发生错误（CS.TLS.RootCAs）…` |
| 插件 `LocalAddr` 无法解析 / `Addr` 为空 | 站点构建阶段（`updateExtInfo`） | 只跳过该插件（日志 `server: 名称 xxx 的HTTP插件配置错误`），配置不拒绝 | `ConfigSitePlugin.LocalAddr 地址无法解析(...)` |
| `SiteProxy.Protocols` 非法 / `ProxyURL` 非法 | 站点构建阶段（`newProxySet`） | 只跳过该代理条目（日志 `站点 Proxy 配置存在错误`），其它条目与站点照常；引用它的规则会 502 | `ConfigSiteProxy.Protocols: h2c 不能与 http1/http2/http3 组合…` |
| `Site.Forward` 规则错误 | 站点构建阶段（`compileForwards`） | 只跳过该条规则并打印日志 | `转发规则 RedirectCode=... 无效，仅支持 300-399`、正则编译失败等 |

> 结论：**只有 `Connect` 相关的校验会“整次拒绝”**；证书、插件、代理、转发规则的问题都是局部降级 + 日志。

---

## 6. 常见坑清单

1. **漏写 `Status: true`**：`Listen`、`Site`、`SitePlugin`、`SiteForward`、`SiteConnect` 全部默认关闭。
2. **`Site.Forward` 的键是 Host，不是名字**。写 `"api": {...}` 永远不会命中，除非请求的 Host 真是 `api`。
   常用键：`"example.com"`、`"*.example.com"`、`"*"`（只匹配不带端口的主机，即 80/443）、`"*:8080"`（任意主机 + 8080 端口）。
3. **`Host` 要带端口**。`Site.Host` 与 `Forward` 的键都按请求的 `Host`（含端口，非 80/443 时）匹配；
   监听 `:8080` 时请写 `"example.com:8080"`。
   注意 **`Site.Host` 里 `"*"` 不是“任意 Host”**（只匹配单标签主机如 `localhost`，且要求请求不带端口），
   也没有 `"*:8080"` 这种兜底 —— 多级域名要写足层数（`"*.*"`、`"*.*.*"`）或逐个列出；`Forward` 键才有 `"*"` / `"*:8080"` 兜底。
4. **用 `0`/`false` 覆盖不了公共模板**（见 3.1）。
5. **`RedirectCode` 只能 `0` 或 `300–399`**。`200`、`1`、`404` 会让整条规则被忽略。
   想要“用完整 URL 做匹配”，把 `RedirectCode` 写成**负数**（见 config-sites.md）。
6. **`Proxy` 名字写错 = 502**，不会回落到 `default`；`default` 也只是个普通名字，必须真的配置过。
7. **`Plugin.HTTP.Addr` 只接 `host:port`**，不要写 `https://...`；`Addr` 对 RPC 与 HTTP 都是必填，协议用 `Scheme`，Host 头用 `Host`。
8. **`Header.MIME` 的键必须带点且小写**（`.js`）；`Ext` 例外——不带点会自动补。
9. **`Header.MIME` 的值为 `""`** 表示**封禁**该后缀（返回 403）。
10. **`Dynamic.CacheStaticFileDir` 的相对路径是相对站点 `Root`**，不是进程工作目录；且**只有 `Dynamic.Cache: true` 时才会读取**。
    另外 `Dot.SaveStatic(path)` 的路径是相对站点 `Root`，不会自动加 `CacheStaticFileDir` 前缀，模板里要自己带上。
11. **`Directory.Virtual` 写的是“文件系统路径”，不是 URL 前缀**：`["/static/"]` 会把根目录变成 `/`（在文件系统根找 `static/x`）。
    正确写法形如 `["/srv/site-files/static"]`（最后一段 `static` 对应 URL 首段，父目录成为新根）。
12. **`Config.LoadConfigFile` 只认主配置的 `mtime`**；子配置变动要靠目录监听（`cmd/main` 已实现）。
13. **TOML 里带点的 map 键必须加引号**：`[Sites.Site.Header.Static.".html"]`。
14. **单位混用**：`Session.Expired: 1200` 是 20 分钟而不是 1.2 秒；`ReadTimeout: 1200` 是 1.2 秒而不是 20 分钟。
15. **`Connect` 是组级配置**，写在 `Sites.Public.Connect`，不受任何 `PublicName` 引用影响。
16. **`Connect.Allow` 的通配子域不能带端口**：`*.example.com` ✅，`*.example.com:443` ❌（非法规则 → 整份配置被拒）。
17. **`Site.Log` 目前未实现**：`Level` 只有 `0`（禁用）一个取值，`Directory` 不会被使用。
18. **`PageExpired: 0` 不等于“不写缓存头”**：`Header.Static` 未写 `Cache-Control` 时，静态分支会补 `Cache-Control: no-cache`；
    想完全自己控制，就在 `Header.Static[*].Header.Cache-Control` 里显式写一个值。
19. **`Protocols` 写错不会拒绝配置**：只会跳过那个代理条目并打日志，随后引用它的转发规则返回 502。
20. **`WS/SSE/长轮询` 记得留空 `CS.WriteTimeout`/`ReadTimeout`**，否则会被 `http.Server` 强制中断。
21. **修改 `Session.Salt` 只影响新生成的会话 ID**，已下发的 Cookie 在过期/进程重启前仍然有效；会话全部存在内存，进程重启即清空。
22. **`Sites.Public.Proxy` 不是站点的默认出口**（见 3.3），CONNECT 网关除外。
