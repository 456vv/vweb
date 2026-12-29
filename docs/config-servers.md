# `Servers` 段字段参考

覆盖 `Servers.Public.CC`、`Servers.Public.CS`（含 `TLS`）与 `Servers.Listen`。
配置加载/合并规则见 [configuration.md](configuration.md)，启动参数见 [runtime.md](runtime.md)。

```
Servers
├── Public
│   ├── CC map[string]Conn     ← TCP 连接层选项（accept 之后立即套用）
│   └── CS map[string]Server   ← http.Server 参数 + TLS
└── Listen map[string]Listen   ← 键 = "IP:端口"
```

---

## 1. `Servers.Listen`（`config.Listen`）

| 字段 | 类型 | 默认 | 说明 |
| --- | --- | --- | --- |
| `Status` | bool | **`false`** | 是否启动该监听。**必须显式写 `true`**，否则该条目连公共模板都不会合并。 |
| `CC` | object（`Conn`） | 零值 | 连接层参数；`CC.PublicName` 引用 `Servers.Public.CC[name]`。 |
| `CS` | object（`Server`） | 零值 | 服务器参数；`CS.PublicName` 引用 `Servers.Public.CS[name]`。`CS.TLS` 非空即启用 HTTPS。 |

键（`map` 的 key）就是监听地址：

| 写法 | 含义 |
| --- | --- |
| `":8080"` | 所有网卡的 8080（IPv4 + IPv6，具体取决于系统） |
| `"127.0.0.1:8080"` | 只监听回环 |
| `"[::1]:443"` | IPv6 字面量必须加方括号 |
| `"0.0.0.0:80"` | 仅 IPv4 |

示例：

```json
"Servers": {
  "Public": {
    "CC": { "default": { "KeepAlivePeriod": 30000 } },
    "CS": { "default": { "ReadHeaderTimeout": 10000, "IdleTimeout": 60000 } }
  },
  "Listen": {
    ":8080": { "Status": true, "CC": { "PublicName": "default" }, "CS": { "PublicName": "default" } },
    ":8443": {
      "Status": true,
      "CC": { "PublicName": "default" },
      "CS": {
        "PublicName": "default",
        "TLS": { "RootCAs": [{ "CertFile": "ssl/a.crt", "KeyFile": "ssl/a.key" }], "NextProtos": ["h2", "http/1.1"] }
      }
    }
  }
}
```

> 合并：`Listen.CC` / `Listen.CS` 的**非零字段**覆盖公共条目的值；`Status: false` 的条目不参与合并。
> `TLS` 特例：`Listen.CS.TLS` 为 `null`（或空对象）时**保留**公共 `TLS`，无法用空对象关闭证书。

`Listen` 在热重载中的四种归宿（停止 / 新建 / 重启 / 不变）见 [configuration.md 第 2 节](configuration.md#2-servers监听连接服务器参数)。

---

## 2. `Conn`（`Servers.Public.CC[name]`、`Listen.CC`）

TCP 层参数，在 `Accept` 之后、交给 `http.Server` 之前套用（`server/listener.go` 的 `applyConnConfig`）。
**除 `Linger` 外全部是毫秒**。

| 字段 | 类型 | 单位 | 默认 / `0` | 说明与注意 |
| --- | --- | --- | --- | --- |
| `PublicName` | string | — | `""` | 仅用于被 `Listen.CC` 引用；写在公共条目里无意义。 |
| `Deadline` | int64 | 毫秒 | `0` = 不设置 | **已废弃**：在 accept 时刻设置“绝对截止时间”（now + 值），到点直接切断。长下载、SSE、WebSocket 必被切。请改用 `CS.ReadTimeout`/`CS.WriteTimeout`。 |
| `WriteDeadline` | int64 | 毫秒 | `0` = 不设置 | 同上，写方向绝对截止。 |
| `ReadDeadline` | int64 | 毫秒 | `0` = 不设置 | 同上，读方向绝对截止。 |
| `DisableKeepAlive` | bool | — | `false`（启用 TCP keepalive） | `true` → `SetKeepAlive(false)`：内核不再探测死连接，NAT/LB 静默断链后无法及时回收。 |
| `KeepAlivePeriod` | int64 | 毫秒 | `0` = 系统默认（Linux 约 2 小时） | 仅在 keepalive 启用且 `>0` 时调用 `SetKeepAlivePeriod`。**注意**：Windows 10 1709 之前调用此方法会把间隔重置为系统默认（约 1 秒）。Web 场景常用 `30000`（30s）。 |
| `Linger` | int | **秒** | `0` = 不设置 | `>0`：最多等 n 秒把未发送数据发完（超时即丢弃）；`<0`：关闭后由系统在后台继续发送（默认行为）。**`0` 与“未配置”无法区分**，所以无法用 `0` 表达“立刻 RST”。 |
| `Delay` | bool | — | `false` = 关闭 Nagle（`NoDelay=true`） | `true` 才开启 Nagle（合并小包、增加延迟）。 |
| `ReadBuffer` | int | 字节 | `0` = 系统默认 | `SetReadBuffer`；每连接生效，值过大会放大内存与延迟。 |
| `WriteBuffer` | int | 字节 | `0` = 系统默认 | `SetWriteBuffer`。 |

**搭配建议**

- 只想要“连接健康检查”：`"KeepAlivePeriod": 30000`（其余留空）。
- 不要在 `Conn` 里配超时，改在 `CS` 里配（`Conn` 的时间字段是绝对截止，语义与直觉不同）。
- 大文件下载站点不要配 `Deadline`/`WriteDeadline`，否则下载中途被切。
- `SetReadBuffer`/`SetWriteBuffer`/`SetLinger`/`SetNoDelay`/`SetKeepAlive` 的失败会被忽略（兼容旧系统）。

---

## 3. `Server`（`Servers.Public.CS[name]`、`Listen.CS`）

对应 `net/http.Server` 字段，**全部是毫秒**（`MaxHeaderBytes` 例外，是字节）。

| 字段 | 类型 | 单位 | 默认 / `0` | 说明与注意 |
| --- | --- | --- | --- | --- |
| `PublicName` | string | — | `""` | 被 `Listen.CS` 引用用。 |
| `ReadTimeout` | int64 | 毫秒 | `0` = 不限 | 读完整请求（含 body）的最长时间。慢客户端上传会占用连接；建议文件上传接口单独放宽。 |
| `WriteTimeout` | int64 | 毫秒 | `0` = 不限 | 从读完请求头到写完响应的最长时间。**WebSocket/SSE/长轮询必须留空或给足**，否则连接会被强制中断。 |
| `ReadHeaderTimeout` | int64 | 毫秒 | `0` = 不限 | 只覆盖请求头。防 slowloris，建议 `5000`–`10000`。 |
| `IdleTimeout` | int64 | 毫秒 | `0` = 取 `ReadTimeout` | keep-alive 空闲等待上限。浏览器复用连接时常用 `60000`。 |
| `MaxHeaderBytes` | int | 字节 | `0` = `http.DefaultMaxHeaderBytes`（1 MiB） | 请求行 + 头 + 被 `100-continue` 之前的 body 的上限；超限返回 431。 |
| `DisableKeepAlives` | bool | — | `false` = 启用 | `true` → `SetKeepAlivesEnabled(false)`，响应带 `Connection: close`，每个请求一条 TCP。 |
| `ShutdownConn` | bool | — | `false` = 立刻断开 | `true` → 停机/重启该监听时走 `http.Server.Shutdown`：不再 accept，等正在处理的请求（含下载中响应）结束，最长 30 秒，超时再 `Close`。**这是热重载不断业务的开关**。 |
| `DisableGeneralOptionsHandler` | bool | — | `false` | `false` 时 `OPTIONS *` 由标准库直接应答 `200 OK` + `Content-Length: 0`；`true` 时交给路由处理。 |
| `TLS` | object | — | `null` = 明文 | 非 `null` 即启用 TLS，详见下一节。 |

**搭配建议**

| 场景 | 推荐组合 |
| --- | --- |
| 普通动态站点 | `ReadHeaderTimeout: 10000`、`IdleTimeout: 60000`，`ReadTimeout`/`WriteTimeout` 留空（避免长响应被切） |
| 纯静态 / 抗攻击 | `ReadTimeout: 15000`、`WriteTimeout: 60000`、`ReadHeaderTimeout: 5000` |
| WebSocket / gRPC-Web / SSE | `ReadTimeout: 0`、`WriteTimeout: 0`，只留 `ReadHeaderTimeout` 与 `IdleTimeout: 0` |
| 需要热重载不掉连接 | `ShutdownConn: true` |

> 同一个 `ServerTLS` 被多个 `Listen` 引用时，证书只在各自 `ConfigServer` 时加载一次并各自持有 `tls.Config`；
> 加载失败会让该监听准备失败（新地址起不来，重启则保留旧监听），详见 configuration.md 的 5.1。

---

## 4. `TLS`（`config.ServerTLS`）

```json
"TLS": {
  "RootCAs": [{ "CertFile": "ssl/server.crt", "KeyFile": "ssl/server.key" }],
  "NextProtos": ["h2", "http/1.1"],
  "CipherSuites": [],
  "SessionTicketsDisabled": false,
  "DynamicRecordSizingDisabled": false,
  "MinVersion": 771,
  "MaxVersion": 772,
  "ClientCAs": ["ssl/client-ca.pem"]
}
```

| 字段 | 类型 | 默认 | 说明与注意 |
| --- | --- | --- | --- |
| `RootCAs` | `[]{CertFile,KeyFile}` | 空 | **服务端证书**（历史命名，实际是证书链）。可配多张，握手时按 SNI 自动选择。只支持 **PEM**（`.pem`/`.crt`，`tls.LoadX509KeyPair`）；**任一条目加载失败都会让该监听准备失败**（`解析服务端证书发生错误（CS.TLS.RootCAs）…`）；配了却一张都没成功加载同样报错（否则握手必然失败）。 |
| `NextProtos` | []string | 空 | ALPN 协议列表。要启用 HTTP/2 必须包含 `"h2"`；空数组 = 不协商 ALPN（HTTP/1.1）。反向代理后端为 gRPC 时也需要 `"h2"`。 |
| `CipherSuites` | []uint16 | 空 = 自动/库默认 | 空时：**仅当该 `CS` 通过 `PublicName` 引用了公共条目**，`ConfigServer` 会调用 `CipherSuitesAuto()` 按 `[MinVersion, MaxVersion]` 从 `tls.CipherSuites()` 中挑**非 Insecure** 套件填充，并把 `MaxVersion=0` 补成 TLS 1.3、`MinVersion > MaxVersion` 时把 `MinVersion` 拉到 `MaxVersion`。**直接写在 `Listen.CS` 里（不引用公共）时不会自动填充**，空值交回 Go 默认套件（同时 `MaxVersion=0` 也保持“最高版本”语义）。**只影响 TLS 1.0–1.2**，TLS 1.3 套件不可配置。 |
| `SessionTicketsDisabled` | bool | `false` | `true` 禁用会话票据（Session Ticket 恢复）。 |
| `DynamicRecordSizingDisabled` | bool | `false` | `true` 禁用 TLS 记录大小自适应（首包更小、延迟略高，抗流量放大更好）。 |
| `MinVersion` | uint16 | `0` = 库默认 | 数值而非字符串：`769`=TLS1.0、`770`=TLS1.1、`771`=TLS1.2、`772`=TLS1.3。现代 Go 服务端默认最低 TLS 1.2；**生产建议显式 `771`**。 |
| `MaxVersion` | uint16 | `0` = 最高 | 同上；`772` = TLS 1.3。 |
| `ClientCAs` | []string | 空 | 客户端 CA（`.pem`/`.crt`/`.cer`，`.cer` 按 DER 解析）。加载前会先克隆**系统证书池**再追加。**至少成功加载 1 张时**会自动把 `ClientAuth` 提升为 `RequireAndVerifyClientCert`，即开启 **mTLS**；一张都没加载成功则保持“不要求客户端证书”（避免整站握手失败，但会打错误日志）。 |

**常见错误写法**

| 错误 | 后果 | 正确做法 |
| --- | --- | --- |
| `"MinVersion": "TLS1.2"` | 解析失败（类型不符） | `"MinVersion": 771` |
| 只配 `RootCAs` 不配 `NextProtos` | 无法协商 h2；浏览器回落 HTTP/1.1 | 加 `"NextProtos": ["h2", "http/1.1"]` |
| `RootCAs` 填 CA 证书 | 握手失败（缺私钥） | `RootCAs` 放**服务器证书 + 私钥**；CA 放 `ClientCAs` |
| `RootCAs` 里某一对路径写错 | 整个监听起不来（不是只跳过坏的那张） | 核对路径；相对路径相对进程工作目录（`-RootDir`） |
| 用 `MaxVersion: 771` 又想用 h2 | 可行，但 h2 要求在 TLS1.2 中启用 AEAD 套件 | 保留默认 `CipherSuites: []` 让库自动挑 |
| `"TLS": {}` 想关掉公共 TLS | 无效（空结构被当作“没配”，继续继承公共 TLS） | 引用一个不带 TLS 的公共 `CS` |

---

## 5. 部署检查清单

1. 每个要用的地址都有 `"Status": true`。
2. HTTPS 监听的 `CS.TLS.RootCAs` 指向**真实存在**的证书与私钥（相对路径相对进程工作目录）。
3. `IdleTimeout` 不要大于前置 LB 的空闲超时（否则会收到已被 LB 关闭的连接）。
4. `ShutdownConn: true` + 合适的 `Group.CloseTimeout` 才能做到“热重载/停机不中断在途请求”。
5. 需要 HTTP/2 时：`NextProtos` 含 `"h2"`，且客户端侧 `Protocols` 没被限制为 `["http1"]`。
6. 用 `ClientCAs` 开启 mTLS 后，确认客户端确实会出示证书（否则握手失败表现为连接被立即关闭）。
