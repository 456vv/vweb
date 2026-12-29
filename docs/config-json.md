# 完整 JSON 配置示例

> 字段含义、单位与默认值见 [config-servers.md](config-servers.md) 与 [config-sites.md](config-sites.md)；
> 加载/合并/校验规则见 [configuration.md](configuration.md)；运行时选项见 [runtime.md](runtime.md)；
> 动态模板与静态化见 [dynamic.md](dynamic.md)。

JSON 不支持注释（`encoding/json` 会直接报错），所以本页只给纯 JSON，说明放在代码块后面。

---

## 1. 最小可用配置

```json
{
  "Servers": {
    "Listen": {
      ":8080": { "Status": true }
    }
  },
  "Sites": {
    "Site": [
      {
        "Status": true,
        "Identity": "static",
        "Host": ["127.0.0.1:8080", "localhost:8080"],
        "Directory": { "Root": "wwwroot" },
        "IndexFile": ["index.html"]
      }
    ]
  }
}
```

| 要点 | 说明 |
| --- | --- |
| `Status: true` | `Listen` 与 `Site` 都默认 `false`，漏写即不生效（连公共模板都不会合并） |
| `Host` 带端口 | 监听 `:8080` 时请求的 `Host` 含 `:8080`，所以这里必须带端口（`"*"` 只匹配单标签且不带端口的主机，兜不住） |
| `Root` 相对路径 | 相对进程工作目录（`-RootDir`，启动时 `chdir`） |
| 没有 `CC` / `CS` | 全部取零值，等于“不限超时、启用 keep-alive、明文” |

---

## 2. 完整示例

> 本示例按 `server/config/config.go` 的结构**逐字段写全**：`Config` → `Servers`（`Public.CC/CS`、`Listen`）、
> `Sites`（`Public` 的 `Header`/`Session`/`Dynamic`/`Proxy`/`Plugin`/`Forward`/`Connect`，以及 `Site` 的
> `Directory`/`IndexFile`/`Dynamic`/`Header`/`Session`/`Log`/`Forward`/`Proxy`/`Plugin`/`ErrorPage`）。
> 个别字段只在某一条目里写全（如 `SiteProxy.TLS`、`SitePluginTLS`），其余条目引用它或留默认，说明见第 3 节。

```json
{
  "Servers": {
    "Public": {
      "CC": {
        "default": {
          "PublicName": "",
          "Deadline": 0,
          "WriteDeadline": 0,
          "ReadDeadline": 0,
          "DisableKeepAlive": false,
          "KeepAlivePeriod": 30000,
          "Linger": 0,
          "Delay": false,
          "ReadBuffer": 0,
          "WriteBuffer": 0
        }
      },
      "CS": {
        "default": {
          "PublicName": "",
          "ReadTimeout": 0,
          "WriteTimeout": 0,
          "ReadHeaderTimeout": 10000,
          "IdleTimeout": 60000,
          "MaxHeaderBytes": 1048576,
          "DisableKeepAlives": false,
          "ShutdownConn": true,
          "DisableGeneralOptionsHandler": false,
          "TLS": null
        },
        "https": {
          "PublicName": "default",
          "ReadTimeout": 0,
          "WriteTimeout": 0,
          "ReadHeaderTimeout": 0,
          "IdleTimeout": 0,
          "MaxHeaderBytes": 0,
          "DisableKeepAlives": false,
          "ShutdownConn": false,
          "DisableGeneralOptionsHandler": false,
          "TLS": {
            "RootCAs": [
              { "CertFile": "ssl/example.crt", "KeyFile": "ssl/example.key" }
            ],
            "NextProtos": ["h2", "http/1.1"],
            "CipherSuites": [],
            "SessionTicketsDisabled": false,
            "DynamicRecordSizingDisabled": false,
            "MinVersion": 771,
            "MaxVersion": 772,
            "ClientCAs": []
          }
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
        "CS": { "PublicName": "https" }
      }
    }
  },

  "Sites": {
    "Public": {
      "Header": {
        "default": {
          "PublicName": "",
          "Static": {
            "*": {
              "Header": { "X-Content-Type-Options": ["nosniff"] },
              "PageExpired": 86400
            },
            ".html": {
              "Header": { "Cache-Control": ["public, max-age=60"] },
              "PageExpired": 60
            }
          },
          "Dynamic": {
            "*": { "Header": { "Cache-Control": ["no-store"] }, "PageExpired": 0 }
          },
          "MIME": {
            ".js": "application/javascript; charset=utf-8",
            ".css": "text/css; charset=utf-8",
            ".json": "application/json; charset=utf-8",
            ".webp": "image/webp",
            ".wasm": "application/wasm",
            ".bak": ""
          }
        }
      },

      "Session": {
        "default": {
          "PublicName": "",
          "Name": "VID",
          "Expired": 1200,
          "Size": 64,
          "Salt": ""
        },
        "long": {
          "PublicName": "default",
          "Name": "",
          "Expired": 604800,
          "Size": 0,
          "Salt": ""
        }
      },

      "Dynamic": {
        "default": {
          "PublicName": "",
          "Ext": [".go", ".md"],
          "Cache": true,
          "CacheParseTimeout": 60,
          "CacheStaticFileDir": "",
          "CacheStaticTimeout": 0
        }
      },

      "Proxy": {
        "default": {
          "PublicName": "",
          "Addr": "",
          "Host": "",
          "Scheme": "",
          "Protocols": ["http1", "http2"],
          "ProxyURL": "",
          "LocalAddr": "",
          "DialTimeout": 10000,
          "DataTimeout": 300000,
          "HalfCloseTimeout": 30000,
          "KeepAlive": 30000,
          "FallbackDelay": 300,
          "TLS": null,
          "TLSHandshakeTimeout": 10000,
          "DisableKeepAlives": false,
          "DisableCompression": false,
          "MaxIdleConns": 100,
          "MaxIdleConnsPerHost": 32,
          "MaxConnsPerHost": 0,
          "IdleConnTimeout": 90000,
          "ResponseHeaderTimeout": 30000,
          "ExpectContinueTimeout": 1000,
          "MaxResponseHeaderBytes": 0,
          "ReadBufferSize": 0,
          "WriteBufferSize": 0,
          "ForceAttemptHTTP2": true,
          "HostMode": "target",
          "XForwardedEnable": true,
          "ErrorPageEnabled": true,
          "MaxBodySize": 0,
          "ProxyConnectHeader": { "X-Trace": ["abc"] }
        }
      },

      "Plugin": {
        "RPC": {
          "default": {
            "PublicName": "",
            "Status": true,
            "Addr": "127.0.0.1:9001",
            "LocalAddr": "",
            "Timeout": 5000,
            "KeepAlive": 30000,
            "FallbackDelay": 300,
            "IdeConn": 10,
            "Path": "/_goRPC_",
            "MaxConn": 100
          }
        },
        "HTTP": {
          "gateway": {
            "PublicName": "",
            "Status": true,
            "Addr": "127.0.0.1:9000",
            "LocalAddr": "",
            "Timeout": 3000,
            "KeepAlive": 30000,
            "FallbackDelay": 300,
            "Path": "",
            "MaxConn": 0,
            "ProxyURL": "",
            "Host": "backend",
            "Scheme": "http",
            "TLS": null,
            "TLSHandshakeTimeout": 10000,
            "DisableKeepAlives": false,
            "DisableCompression": false,
            "MaxIdleConnsPerHost": 32,
            "MaxConnsPerHost": 0,
            "IdleConnTimeout": 90000,
            "ResponseHeaderTimeout": 30000,
            "ExpectContinueTimeout": 1000,
            "ProxyConnectHeader": {},
            "MaxResponseHeaderBytes": 0,
            "ReadBufferSize": 0,
            "WriteBufferSize": 0,
            "ForceAttemptHTTP2": true
          }
        }
      },

      "Forward": {
        "fallback": {
          "PublicName": "",
          "List": [
            {
              "Status": true,
              "Path": ["^/healthz$"],
              "ExcludePath": [],
              "RePath": "/healthz.html",
              "RedirectCode": 0,
              "End": true,
              "Proxy": ""
            }
          ]
        }
      },

      "Connect": [{
        "Status": false,
        "Proxy": "default",
        "Allow": ["*:443", "*.example.com", "10.0.0.0/8"],
        "Deny": ["169.254.169.254:80"],
        "ClientAllow": ["10.0.0.0/8", "192.168.*.*"],
        "ClientDeny": ["10.1.2.3"],
        "ClientIPHeader": ["X-Forwarded-For"]
      }]
    },

    "Site": [
      {
        "Status": true,
        "Name": "主站",
        "Identity": "example",
        "Host": ["example.com", "www.example.com", "127.0.0.1:8080"],

        "Directory": {
          "Root": "wwwroot/example",
          "Virtual": ["wwwroot/shared/static", "/data/uploads"]
        },
        "IndexFile": ["index.html", "index.md"],

        "Dynamic": { "PublicName": "default" },
        "Header": { "PublicName": "default" },
        "Session": { "PublicName": "long" },
        "Log": { "Level": 0, "Directory": "" },
        "Forward": {
          "*": { "PublicName": "fallback" },
          "*:8080": { "PublicName": "fallback" }
        },

        "Proxy": {
          "api": {
            "PublicName": "default",
            "Addr": "10.0.0.9:8443",
            "Host": "api.internal",
            "Scheme": "https",
            "Protocols": ["http1"],
            "LocalAddr": "",
            "DataTimeout": 60000,
            "MaxIdleConnsPerHost": 64,
            "TLS": {
              "ServerName": "api.internal",
              "InsecureSkipVerify": false,
              "NextProtos": ["http/1.1"],
              "CipherSuites": [],
              "ClientSessionCache": 64,
              "CurvePreferences": [23, 24],
              "RootCAs": ["ssl/internal-ca.crt"]
            }
          },
          "grpc": {
            "Protocols": ["h2c"],
            "ResponseHeaderTimeout": 0
          },
          "ws": {
            "Protocols": ["http1"],
            "DataTimeout": 300000,
            "HalfCloseTimeout": 30000,
            "DisableCompression": true
          },
          "exit": {
            "ProxyURL": "http://user:pass@10.0.0.1:3128",
            "LocalAddr": "127.0.0.1",
            "DialTimeout": 5000
          }
        },

        "Plugin": {
          "RPC": {
            "user": { "PublicName": "default", "Status": true, "Addr": "127.0.0.1:9001" }
          },
          "HTTP": {
            "weather": {
              "PublicName": "gateway",
              "Status": true,
              "Addr": "api.weather.example.com:443",
              "Scheme": "https",
              "TLS": {
                "ServerName": "api.weather.example.com",
                "InsecureSkipVerify": false,
                "NextProtos": ["h2", "http/1.1"],
                "CipherSuites": [],
                "ClientSessionCache": 0,
                "CurvePreferences": [],
                "RootCAs": []
              }
            }
          }
        },

        "ErrorPage": {
          "404": "404.html",
          "403": "403.html",
          "502": "502.html"
        }
      },
      {
        "Status": true,
        "Name": "API 网关",
        "Identity": "api",
        "Host": ["api.example.com"],
        "Directory": { "Root": "wwwroot/api" },
        "IndexFile": ["index.html"],
        "Forward": {
          "api.example.com": {
            "List": [
              {
                "Status": true,
                "Path": ["^/v1/(.*)$"],
                "ExcludePath": ["^/v1/health$"],
                "RePath": "http://127.0.0.1:8081/$1",
                "End": true,
                "Proxy": "api"
              },
              {
                "Status": true,
                "Path": ["^/legacy/(.*)$"],
                "RePath": "https://legacy.example.com/$1",
                "RedirectCode": 308,
                "End": true
              }
            ]
          }
        },
        "Proxy": {
          "api": { "PublicName": "default", "Protocols": ["http1"] }
        }
      }
    ]
  }
}
```

结构对照（示例里每类结构体的位置）：

| 结构体（config.go） | 示例位置 |
| --- | --- |
| `Config` / `Servers` / `Sites` | 顶层 `Servers`、`Sites` |
| `ServerPublic` / `Conn` / `Server` / `ServerTLS` / `Listen` | `Servers.Public.CC.default`、`Servers.Public.CS.{default,https}`、`Servers.Listen.*` |
| `SitePublic` | `Sites.Public`（`Header`/`Session`/`Dynamic`/`Proxy`/`Plugin`/`Forward`/`Connect`） |
| `SiteHeader(Type)` / `SiteSession` / `SiteDynamic` | `Sites.Public.*` 的 `default` 条目 |
| `SiteProxy` | `Sites.Public.Proxy.default`（传输层调参）+ 站点 `example` 的 `api`/`grpc`/`ws`/`exit`（`Addr`/`Host`/`Scheme`/`TLS`/`ProxyURL`/`LocalAddr`） |
| `SitePlugins` / `SitePlugin` / `SitePluginTLS` | `Sites.Public.Plugin.{RPC,HTTP}` 与站点 `example` 的 `Plugin`（`TLS` 在 `weather` 里写全） |
| `SiteForwards` / `SiteForward` | `Sites.Public.Forward.fallback` 与站点 `api` 的 `Forward` |
| `SiteConnect` | `Sites.Public.Connect`（数组） |
| `Site` / `SiteDirectory` / `SiteLog` | `Sites.Site[0]`（`Log` 为预留字段） |

> `Public` 下的每个条目都按“字段全写、值取默认”列出（含 `PublicName: ""` 这类占位）。
> 唯一例外是指针字段 `TLS`：它的默认值就是 `nil`，所以这里写 `null`（TOML 没有 `null`，直接省略该键）；
> 完整的 TLS 写法见站点 `api`（上游代理）与 `weather`（HTTP 插件）条目。

---

## 3. 逐段说明

### 3.1 `Servers.Public.CC.default`

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `Deadline` / `WriteDeadline` / `ReadDeadline` | `0` | `0` = 不设置（零值不合并）；**填正数**会在 accept 时刻固定一个绝对截止时间，长下载/SSE/WebSocket 会被硬切 |
| `KeepAlivePeriod` | `30000` | 30 秒一次 TCP 保活探测（**毫秒**） |
| `Linger` | `0` | 不设置（**秒**）；要“立刻 RST”无法用 `0` 表达，只能省略 |
| `Delay` | `false` | 关闭 Nagle，小包立即发送 |
| `ReadBuffer` / `WriteBuffer` | `0` | 用系统默认缓冲区 |

> 超时仍建议用 `CS.ReadTimeout` / `CS.WriteTimeout` 而不是那三个 Deadline。
> 公共条目里 `PublicName` 写 `""` 只是“占位”，引用自己无意义；另外 `KeepAlive`、`NoDelay` 字段已废弃。

### 3.2 `Servers.Public.CS`

`default` = 明文 HTTP；`https` 引用 `default` 并叠加 `TLS`（握手参数、TLS 版本、证书都在 TLS 段里）。

> 之所以不让 `https` 引用 `default` 的 `TLS`（`default` 本来就没有），是因为 `TLS` 字段的合并特例：
> 空 `TLS` 不会覆盖公共值。

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `ReadTimeout` / `WriteTimeout` | `0` | 不设置（零值不合并）；整请求读写超时，按需填毫秒 |
| `ReadHeaderTimeout` | `10000` | 10 秒读完请求头，防 slowloris |
| `IdleTimeout` | `60000` | keep-alive 空闲 60 秒 |
| `ShutdownConn` | `true` | 停机/热重载时用 `Shutdown` 等请求结束（否则直接断链） |
| `TLS.MinVersion` / `MaxVersion` | `771` / `772` | TLS 1.2 – TLS 1.3（数值，不是字符串） |
| `TLS.CipherSuites` | `[]` | 空 = 自动按版本挑安全套件（仅影响 TLS ≤1.2；仅“引用公共条目”时才自动填充） |
| `TLS.NextProtos` | `["h2","http/1.1"]` | 启用 HTTP/2；不写就没有 h2 |
| `TLS.RootCAs` | `[{CertFile, KeyFile}]` | 服务端证书对，路径相对 `-RootDir` |

### 3.3 `Sites.Public.Header.default`

| 片段 | 作用 |
| --- | --- |
| `Static["*"]` | 所有静态文件的兜底头：`X-Content-Type-Options: nosniff`，缓存 1 天 |
| `Static[".html"]` | 覆盖 `*`：HTML 只缓存 60 秒（精确后缀优先，且不会叠加 `*` 的头） |
| `Dynamic["*"]` | 动态页统一 `Cache-Control: no-store`（动态分支不读 `PageExpired`，所以要写在 `Header` 里） |
| `MIME[".bak"]: ""` | **封禁** `.bak`，请求该类型返回 403 |
| `MIME[".wasm"]` | 正确声明 WebAssembly 的 Content-Type |

### 3.4 `Sites.Public.Session`

`default` 是基线（20 分钟），`long` 引用它并把 `Expired` 改成 7 天（片段，不是完整配置）：

```text
"long": { "PublicName": "default", "Expired": 604800 }
```

> 反向不成立：如果公共模板写了 `Expired: 604800`，站点想改回 `0` 是**无效**的（`0` 会被当成“没配”）。

### 3.5 `Sites.Public.Dynamic.default`

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `Ext` | `[".go", ".md"]` | 这两种后缀交给动态引擎（不写点也会自动补） |
| `Cache` | `true` | 缓存已解析的模板执行器 |
| `CacheParseTimeout` | `60` | 60 秒（**秒**）过期；`0` = 永不过期 |
| `CacheStaticFileDir` | `""` | 未开启静态化；**配置了也只有 `Cache:true` 时才会读** |
| `CacheStaticTimeout` | `0` | 未开启时的占位；一旦启用目录，`0` = 缓存文件永不过期 |

### 3.6 `Sites.Public.Proxy.default`

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `Protocols` | `["http1","http2"]` | 与不写等价（默认两者都开） |
| `DisableKeepAlives` / `DisableCompression` | `false` | 关掉长连接 / 关掉上游 gzip 协商 |
| `MaxIdleConns` / `MaxIdleConnsPerHost` | `100` / `32` | 全局空闲上限、每上游空闲上限（每主机默认只有 2，高并发必须调） |
| `ReadBufferSize` / `WriteBufferSize` | `0` | `0` = 沿用 `DefaultTransport` 的 4KB |
| `ResponseHeaderTimeout` | `30000` | 30 秒等不到响应头就超时（默认不限） |
| `ProxyConnectHeader` | `{"X-Trace":["abc"]}` | 经 HTTP 代理 CONNECT 时附加的请求头（可省略） |
| `HostMode` | `"target"` | `target` = 用 `RePath` 里的主机；`preserve` = 保留客户端 Host |
| `XForwardedEnable` | `true` | **默认是 `false`**，这里显式打开，上游才能拿到真实 IP |
| `ErrorPageEnabled` | `true` | 5xx 用站点错误页，而不是纯文本 |
| `MaxBodySize` | `0` | 不限请求体；开放网关建议给个上限（字节） |

> `Addr` / `Host` / `Scheme` / `ProxyURL` / `LocalAddr` / `TLS` 这些“上游形态”字段留空都等于“按 URL 来”，
> 在站点 `example` 的 `api`/`exit` 条目里各写了一组完整取值。
> `grpc` 与 `ws` 专门为 h2c 与 WebSocket 准备：`h2c`/`http3` 必须**独占**一个代理条目。

### 3.7 `Sites.Public.Plugin`

`SitePlugin` 一个结构体同时装 RPC 与 HTTP 两段字段：`Path`/`MaxConn` 只对 `RPC` 有意义，`Host`/`Scheme`/`TLS`/
`ProxyURL`/`TLSHandshakeTimeout`/`DisableKeepAlives`/`DisableCompression`/`MaxIdleConnsPerHost`/`MaxConnsPerHost`/
`IdleConnTimeout`/`ResponseHeaderTimeout`/`ExpectContinueTimeout`/`ProxyConnectHeader`/`MaxResponseHeaderBytes`/
`ReadBufferSize`/`WriteBufferSize`/`ForceAttemptHTTP2` 只对 `HTTP` 有意义；`Status`/`Addr`/`LocalAddr`/`Timeout`/
`KeepAlive`/`FallbackDelay`/`IdeConn` 是公共的。

| 片段 | 作用 |
| --- | --- |
| `RPC.default` | `Addr` 写 `host:port`，`Path` 是 RPC 路径（默认 `/_goRPC_`），`MaxConn` 是连接池上限，`IdeConn` 是空闲连接数（字段名历史拼写） |
| `HTTP.gateway` | HTTP 上游调参模板；`Host` 非空表示固定 Host 头，`Scheme` 只在 `Addr` 非空时用于补全协议 |

### 3.8 站点 `example`

| 片段 | 作用 |
| --- | --- |
| `Host` 三项 | 域名 + 带端口的形式都要写；`www.example.com` 与 `example.com` 各一条 |
| `Directory.Virtual` | `["wwwroot/shared/static", "/data/uploads"]`：把 `/static/...` 映射到 `wwwroot/shared/static/...`、`/uploads/...` 映射到 `/data/uploads/...`（**写文件系统路径，不是 URL 前缀**） |
| `IndexFile` | `index.html` 优先，其次 `index.md`（动态页） |
| `Log` | `SiteLog` 结构（`Level`/`Directory`）：**预留未实现**，`Level` 只有 `0`（禁用）一个取值，`Directory` 不生效 |
| `Forward["*"]` / `Forward["*:8080"]` | 任意 Host 都追加公共 `fallback` 规则（`/healthz` → `/healthz.html`）。`"*"` 只兜住不带端口的 Host，所以 `127.0.0.1:8080` 这类请求需要 `"*:8080"` |
| `Proxy.api` | 引用公共 `default`，把拨号地址钉到 `10.0.0.9:8443`（`Scheme: "https"`）、Host 头固定 `api.internal`，并用 `TLS` 写全客户端参数（`ServerName`/`InsecureSkipVerify`/`NextProtos`/`CipherSuites`/`ClientSessionCache`/`CurvePreferences`/`RootCAs`，后者是**文件路径列表**，支持 `.cer/.crt/.pem`） |
| `Proxy.exit` | 走 HTTP 代理出口：`ProxyURL` + 本地拨号 IP `LocalAddr`（`"127.0.0.1"` 不带端口时自动补 `:0`） |
| `Plugin.HTTP.weather` | 引用公共 `gateway`，改用 https + 独立 `ServerName`（`Addr` 必须写 `host:port`）；`TLS` 里的 `ClientSessionCache: 64` 表示启用 64 条会话票据缓存 |
| `ErrorPage` | 相对当前根目录；代理错误想用它得开 `ErrorPageEnabled` |

> 公共 `Plugin.HTTP.gateway` 里同时列出了该结构体的 RPC 段字段（`Path`、`MaxConn`）与 HTTP 段全部字段，
> 这样每个字段都有出处；`Path`/`MaxConn` 对 HTTP 插件无效，`TLS` 空指针在 `weather` 里才写。

### 3.9 站点 `api`

| 片段 | 作用 |
| --- | --- |
| `Forward["api.example.com"].List[0]` | `^/v1/(.*)$` → `http://127.0.0.1:8081/$1`，排除 `/v1/health`，`End` 结束后续匹配 |
| `List[1]` | `RedirectCode: 308` → 浏览器地址栏会变（GET 保留方法语义） |
| `Proxy.api` | `Protocols: ["http1"]` 表示与上游只用 HTTP/1.1（老后端） |

---

## 4. 常见改法

| 需求 | 改哪里 |
| --- | --- |
| 换端口 | `Servers.Listen` 的键 + 站点 `Host`（记得带端口）+ `Forward` 的键 |
| 上 HTTPS | 给 `CS` 加 `TLS`，并让 `Listen.CS` 引用它 |
| 关掉静态缓存 | `Header.Static[".html"].PageExpired: 0` 且不要在 `Header` 里写 `Cache-Control`（否则会被补 `no-cache`；不写 `PageExpired` 又没写 `Cache-Control` 时也会补 `no-cache`） |
| 会话 30 天 | `Session.Expired: 2592000`（**秒**） |
| 大文件上传 | `Proxy.MaxBodySize: 0`、`CS.ReadTimeout: 0` |
| 让后端看到真实 IP | 目标 `Proxy.XForwardedEnable: true` |
| 让 502 走错误页 | 目标 `Proxy.ErrorPageEnabled: true` + `Site.ErrorPage["502"]` |
| 反向代理超时 | `Proxy.ResponseHeaderTimeout`、`Proxy.DataTimeout`（毫秒） |
| 静态文件 403 | 检查 `Header.MIME` 是否给该后缀写了 `""` |
| 动态页不缓存执行器 | `Dynamic.Cache: false` |
| 让 /blog 这种动态页落盘成静态 | `Dynamic.Cache: true` + `CacheStaticFileDir` + 模板里调 `Dot.SaveStatic`（路径要自带目录前缀） |
