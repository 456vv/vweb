# 完整 JSON 配置示例

> 字段含义、单位与默认值见 [config-servers.md](config-servers.md) 与 [config-sites.md](config-sites.md)；
> 加载/合并/校验规则见 [configuration.md](configuration.md)。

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
| `Status: true` | `Listen` 与 `Site` 都默认 `false`，漏写即不生效 |
| `Host` 带端口 | 监听 `:8080` 时请求的 `Host` 含 `:8080`，所以这里必须带端口（或写 `"*"`） |
| `Root` 相对路径 | 相对进程工作目录（`-RootDir`，启动时 `chdir`） |
| 没有 `CC` / `CS` | 全部取零值，等于“不限超时、启用 keep-alive、明文” |

---

## 2. 完整示例

```json
{
  "Servers": {
    "Public": {
      "CC": {
        "default": {
          "PublicName": "default",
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
          "PublicName": "default",
          "ReadHeaderTimeout": 10000,
          "IdleTimeout": 60000,
          "MaxHeaderBytes": 1048576,
          "DisableKeepAlives": false,
          "ShutdownConn": true,
          "DisableGeneralOptionsHandler": false
        },
        "https": {
          "PublicName": "default",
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
          "PublicName": "default",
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
          "PublicName": "default",
          "Name": "VID",
          "Expired": 1200,
          "Size": 64,
          "Salt": ""
        },
        "long": {
          "PublicName": "default",
          "Expired": 604800
        }
      },

      "Dynamic": {
        "default": {
          "PublicName": "default",
          "Ext": [".go", ".md"],
          "Cache": true,
          "CacheParseTimeout": 60,
          "CacheStaticFileDir": "",
          "CacheStaticTimeout": 0
        }
      },

      "Proxy": {
        "default": {
          "PublicName": "default",
          "Protocols": ["http1", "http2"],
          "DialTimeout": 10000,
          "DataTimeout": 300000,
          "HalfCloseTimeout": 30000,
          "KeepAlive": 30000,
          "FallbackDelay": 300,
          "TLSHandshakeTimeout": 10000,
          "MaxIdleConns": 100,
          "MaxIdleConnsPerHost": 32,
          "MaxConnsPerHost": 0,
          "IdleConnTimeout": 90000,
          "ResponseHeaderTimeout": 30000,
          "ExpectContinueTimeout": 1000,
          "MaxResponseHeaderBytes": 0,
          "ForceAttemptHTTP2": true,
          "HostMode": "target",
          "XForwardedEnable": true,
          "ErrorPageEnabled": true,
          "MaxBodySize": 0
        }
      },

      "Plugin": {
        "RPC": {
          "default": {
            "PublicName": "default",
            "Status": true,
            "Addr": "127.0.0.1:9001",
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
            "PublicName": "default",
            "Status": true,
            "Addr": "127.0.0.1:9000",
            "Scheme": "http",
            "Host": "backend",
            "Timeout": 3000,
            "IdleConnTimeout": 90000,
            "MaxIdleConnsPerHost": 32,
            "ForceAttemptHTTP2": true
          }
        }
      },

      "Forward": {
        "fallback": {
          "PublicName": "default",
          "List": [
            {
              "Status": true,
              "Path": ["^/healthz$"],
              "RePath": "/healthz.html",
              "End": true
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
        "Forward": { "*": { "PublicName": "fallback" } },

        "Proxy": {
          "api": {
            "PublicName": "default",
            "Addr": "10.0.0.9:8080",
            "Host": "api.internal",
            "Protocols": ["http1"],
            "DataTimeout": 60000,
            "MaxIdleConnsPerHost": 64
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
              "TLS": { "ServerName": "api.weather.example.com", "NextProtos": ["h2", "http/1.1"] }
            }
          }
        },

        "ErrorPage": {
          "404": "404.html",
          "500": "500.html"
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

---

## 3. 逐段说明

### 3.1 `Servers.Public.CC.default`

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `KeepAlivePeriod` | `30000` | 30 秒一次 TCP 保活探测（**毫秒**） |
| `Linger` | `0` | 不设置（**秒**）；要“立刻 RST”无法用 `0` 表达，只能省略或切换实现 |
| `Delay` | `false` | 关闭 Nagle，小包立即发送 |
| `ReadBuffer` / `WriteBuffer` | `0` | 用系统默认缓冲区 |

> 这里刻意**没有**写 `Deadline` / `ReadDeadline` / `WriteDeadline`：它们会在 accept 时刻固定一个绝对截止时间，
> 长下载/SSE/WebSocket 会被硬切。用 `CS.ReadTimeout` / `CS.WriteTimeout` 代替。

### 3.2 `Servers.Public.CS`

`default` = 明文 HTTP；`https` 引用 `default` 并叠加 `TLS`。

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `ReadHeaderTimeout` | `10000` | 10 秒读完请求头，防 slowloris |
| `IdleTimeout` | `60000` | keep-alive 空闲 60 秒 |
| `ShutdownConn` | `true` | 停机/热重载时用 `Shutdown` 等请求结束（否则直接断链） |
| `TLS.MinVersion` / `MaxVersion` | `771` / `772` | TLS 1.2 – TLS 1.3（数值，不是字符串） |
| `TLS.CipherSuites` | `[]` | 自动按版本挑安全套件（只影响 TLS ≤1.2） |
| `TLS.NextProtos` | `["h2","http/1.1"]` | 启用 HTTP/2；不写就没有 h2 |

### 3.3 `Sites.Public.Header.default`

| 片段 | 作用 |
| --- | --- |
| `Static["*"]` | 所有静态文件的兜底头：`X-Content-Type-Options: nosniff`，缓存 1 天 |
| `Static[".html"]` | 覆盖 `*`：HTML 只缓存 60 秒（精确后缀优先于 `*`） |
| `Dynamic["*"]` | 动态页统一 `Cache-Control: no-store` |
| `MIME[".bak"]: ""` | **封禁** `.bak`，请求该类型返回 403 |
| `MIME[".wasm"]` | 正确声明 WebAssembly 的 Content-Type |

### 3.4 `Sites.Public.Session`

`default` 是基线（20 分钟），`long` 引用它并把 `Expired` 改成 7 天（片段，不是完整配置）：

```text
"long": { "PublicName": "default", "Expired": 604800 }
```

> 反向不成立：如果公共模板写了 `Updated: 604800`，站点想改回 `0` 是**无效**的（`0` 会被当成“没配”）。

### 3.5 `Sites.Public.Dynamic.default`

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `Ext` | `[".go", ".md"]` | 这两种后缀交给动态引擎（不写点也会自动补） |
| `Cache` | `true` | 缓存已解析的模板执行器 |
| `CacheParseTimeout` | `60` | 60 秒（**秒**）过期；`0` = 永不过期 |
| `CacheStaticFileDir` | `""` | 未开启静态化 |
| `CacheStaticTimeout` | `0` | 未开启时的占位；一旦启用目录，`0` = 缓存文件永不过期 |

### 3.6 `Sites.Public.Proxy.default`

| 字段 | 值 | 含义 |
| --- | --- | --- |
| `Protocols` | `["http1","http2"]` | 与不写等价（默认两者都开） |
| `MaxIdleConnsPerHost` | `32` | 每上游最多 32 条空闲连接（默认只有 2，高并发必须调） |
| `ResponseHeaderTimeout` | `30000` | 30 秒等不到响应头就超时（默认不限） |
| `XForwardedEnable` | `true` | **默认是 `false`**，这里显式打开，上游才能拿到真实 IP |
| `ErrorPageEnabled` | `true` | 5xx 用站点错误页，而不是纯文本 |
| `MaxBodySize` | `0` | 不限请求体；开放网关建议给个上限（字节） |

> `grpc` 与 `ws` 专门为 h2c 与 WebSocket 准备：`h2c`/`http3` 必须**独占**一个代理条目。

### 3.7 站点 `example`

| 片段 | 作用 |
| --- | --- |
| `Host` 三项 | 域名 + 带端口的形式都要写；`www.example.com` 与 `example.com` 各一条 |
| `Directory.Virtual` | `["wwwroot/shared/static", "/data/uploads"]`：把 `/static/...` 映射到 `wwwroot/shared/static/...`、`/uploads/...` 映射到 `/data/uploads/...`（**写文件系统路径，不是 URL 前缀**） |
| `IndexFile` | `index.html` 优先，其次 `index.md`（动态页） |
| `Forward["*"]` | 任意 Host 都追加公共 `fallback` 规则（`/healthz` → `/healthz.html`） |
| `Proxy.api` | 引用公共 `default`，再把拨号地址钉到 `10.0.0.9:8080`、Host 头固定 `api.internal` |
| `Plugin.HTTP.weather` | 引用公共 `gateway`，改用 https + 独立 `ServerName` |
| `ErrorPage` | 相对 `Root`；代理错误想用它得开 `ErrorPageEnabled` |

### 3.8 站点 `api`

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
| 关掉静态缓存 | `Header.Static[".html"].PageExpired: 0` 且不要在 `Header` 里写 `Cache-Control` |
| 会话 30 天 | `Session.Expired: 2592000`（**秒**） |
| 大文件上传 | `Proxy.MaxBodySize: 0`、`CS.ReadTimeout: 0` |
| 让后端看到真实 IP | 目标 `Proxy.XForwardedEnable: true` |
| 让 502 走错误页 | 目标 `Proxy.ErrorPageEnabled: true` + `Site.ErrorPage["500"]` |
| 反向代理超时 | `Proxy.ResponseHeaderTimeout`、`Proxy.DataTimeout`（毫秒） |
| 静态文件 403 | 检查 `Header.MIME` 是否给该后缀写了 `""` |
