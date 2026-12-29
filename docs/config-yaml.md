# 完整 YAML 配置示例

> 字段含义、单位与默认值见 [config-servers.md](config-servers.md) 与 [config-sites.md](config-sites.md)；
> 加载/合并/校验规则见 [configuration.md](configuration.md)；运行时选项见 [runtime.md](runtime.md)；
> 动态模板与静态化见 [dynamic.md](dynamic.md)。

YAML 与 JSON 完全等价（同一套 `yaml` tag，即字段名首字母大写）。示例用 `config.yaml`，启动时
`-ConfigFile=config.yaml` 即可。

---

## 1. YAML 写法上的三个雷区

| 雷区 | 错误写法 | 正确写法 | 原因 |
| --- | --- | --- | --- |
| 以 `*` 或 `?` 开头 | `Host: [*.example.com]` | `Host: ["*.example.com"]` | `*` 是 YAML 别名语法，会被当成变量引用 |
| map 键是端口 | `:8080:` | `":8080":` | 冒号是键值分隔符，必须整体加引号 |
| 后缀键含点 | `.html: {...}` | `".html": {...}` | 点号在键里虽然合法，但 `".html"` 更直观且避免歧义 |

另外：

- **缩进必须是空格**（2 或 4 个，全文件一致），Tab 会解析失败。
- 时间/数字别加逗号分隔（`60,000` 会被当成字符串）。
- `yaml` 解析走的是 `goccy/go-yaml` 的**非严格**模式（`ParseFiles` 路径），**未知字段静默忽略**。
- 以 `#` 开头的是注释，**注释可以写在行尾**：`Expired: 1200 # 秒`。
- 不含特殊字符的字符串可以不加引号（`Root: wwwroot`、`Name: 主站`），但 `Addr: 127.0.0.1:9000`
  这类值里带冒号不会出错（YAML 只在“冒号+空格”处分割），为清晰起见建议加引号。

---

## 2. 最小可用配置

```yaml
Servers:
  Listen:
    ":8080":
      Status: true

Sites:
  Site:
    - Status: true
      Identity: static
      Host: ["127.0.0.1:8080", "localhost:8080"]
      Directory:
        Root: wwwroot
      IndexFile: [index.html]
```

---

## 3. 完整示例

```yaml
Servers:
  Public:
    CC:
      default:
        PublicName: ""             # 公共条目里占位（引用自己无意义）
        Deadline: 0                # 毫秒；0 = 不设置（填正数会在 accept 时刻硬切长连接）
        WriteDeadline: 0
        ReadDeadline: 0
        DisableKeepAlive: false
        KeepAlivePeriod: 30000
        Linger: 0
        Delay: false
        ReadBuffer: 0
        WriteBuffer: 0

    CS:
      default:
        PublicName: ""
        ReadTimeout: 0             # 毫秒；0 = 不设置
        WriteTimeout: 0
        ReadHeaderTimeout: 10000
        IdleTimeout: 60000
        MaxHeaderBytes: 1048576
        DisableKeepAlives: false
        ShutdownConn: true
        DisableGeneralOptionsHandler: false
        TLS: null                  # 明文，不配置 TLS
      https:
        PublicName: default
        ReadTimeout: 0             # 以下取零值 = 沿用 default 的值
        WriteTimeout: 0
        ReadHeaderTimeout: 0
        IdleTimeout: 0
        MaxHeaderBytes: 0
        DisableKeepAlives: false
        ShutdownConn: false
        DisableGeneralOptionsHandler: false
        TLS:
          RootCAs:
            - CertFile: ssl/example.crt
              KeyFile: ssl/example.key
          NextProtos: ["h2", "http/1.1"]
          CipherSuites: []
          SessionTicketsDisabled: false
          DynamicRecordSizingDisabled: false
          MinVersion: 771        # TLS 1.2（数值，不是字符串）
          MaxVersion: 772        # TLS 1.3
          ClientCAs: []

  Listen:
    ":8080":
      Status: true
      CC:
        PublicName: default
      CS:
        PublicName: default
    ":8443":
      Status: true
      CC:
        PublicName: default
      CS:
        PublicName: https

Sites:
  Public:
    Header:
      default:
        PublicName: ""
        Static:
          "*":
            Header:
              X-Content-Type-Options: ["nosniff"]
            PageExpired: 86400
          ".html":
            Header:
              Cache-Control: ["public, max-age=60"]
            PageExpired: 60
        Dynamic:
          "*":
            Header:
              Cache-Control: ["no-store"]
            PageExpired: 0
        MIME:
          ".js": application/javascript; charset=utf-8
          ".css": text/css; charset=utf-8
          ".json": application/json; charset=utf-8
          ".wasm": application/wasm
          ".bak": ""            # 空值 = 封禁该后缀（403）

    Session:
      default:
        PublicName: ""
        Name: VID
        Expired: 1200           # 秒
        Size: 64
        Salt: ""
      long:
        PublicName: default
        Name: ""                # 空 = 沿用 default 的 VID
        Expired: 604800         # 7 天（秒）
        Size: 0                 # 0 = 沿用 default 的 64
        Salt: ""

    Dynamic:
      default:
        PublicName: ""
        Ext: [".go", ".md"]
        Cache: true
        CacheParseTimeout: 60   # 秒；0 = 永不过期
        CacheStaticFileDir: ""
        CacheStaticTimeout: 0

    Proxy:
      default:
        PublicName: ""
        Addr: ""                # 上游形态字段留空 = 按 RePath 的 URL 走
        Host: ""
        Scheme: ""
        Protocols: ["http1", "http2"]
        ProxyURL: ""
        LocalAddr: ""
        DialTimeout: 10000
        DataTimeout: 300000
        HalfCloseTimeout: 30000
        KeepAlive: 30000
        FallbackDelay: 300
        TLS: null               # 不配置上游 TLS（完整写法见站点 api 条目）
        TLSHandshakeTimeout: 10000
        DisableKeepAlives: false
        DisableCompression: false
        MaxIdleConns: 100
        MaxIdleConnsPerHost: 32
        MaxConnsPerHost: 0
        IdleConnTimeout: 90000
        ResponseHeaderTimeout: 30000
        ExpectContinueTimeout: 1000
        MaxResponseHeaderBytes: 0
        ReadBufferSize: 0         # 字节；0 = 沿用 DefaultTransport 的 4KB
        WriteBufferSize: 0
        ForceAttemptHTTP2: true
        HostMode: target        # target | preserve
        XForwardedEnable: true  # 默认 false
        ErrorPageEnabled: true  # 默认 false
        MaxBodySize: 0          # 字节，0 = 不限
        ProxyConnectHeader:     # 经 HTTP 代理 CONNECT 时附加的请求头
          X-Trace: ["abc"]

    Plugin:
      RPC:
        default:
          PublicName: ""
          Status: true
          Addr: 127.0.0.1:9001
          LocalAddr: ""
          Timeout: 5000
          KeepAlive: 30000
          FallbackDelay: 300
          IdeConn: 10
          Path: /_goRPC_
          MaxConn: 100
      HTTP:
        gateway:
          PublicName: ""
          Status: true
          Addr: 127.0.0.1:9000
          LocalAddr: ""
          Timeout: 3000
          KeepAlive: 30000
          FallbackDelay: 300
          Path: ""                # RPC 专用字段，HTTP 无效（此处仅为列全）
          MaxConn: 0              # RPC 专用字段，HTTP 无效
          ProxyURL: ""
          Scheme: http
          Host: backend
          TLS: null               # 完整写法见站点 weather 条目
          TLSHandshakeTimeout: 10000
          DisableKeepAlives: false
          DisableCompression: false
          MaxIdleConnsPerHost: 32
          MaxConnsPerHost: 0
          IdleConnTimeout: 90000
          ResponseHeaderTimeout: 30000
          ExpectContinueTimeout: 1000
          ProxyConnectHeader: {}
          MaxResponseHeaderBytes: 0
          ReadBufferSize: 0
          WriteBufferSize: 0
          ForceAttemptHTTP2: true

    Forward:
      fallback:
        PublicName: ""
        List:
          - Status: true
            Path: ["^/healthz$"]
            ExcludePath: []
            RePath: /healthz.html
            RedirectCode: 0      # 0 = 不转向
            End: true
            Proxy: ""            # 空 = 使用 default 代理

    Connect:
      - Status: false
        Proxy: default          # 必须是 Sites.Public.Proxy 里显式存在的名字
        Allow: ["*:443", "*.example.com", "10.0.0.0/8"]
        Deny: ["169.254.169.254:80"]
        ClientAllow: ["10.0.0.0/8", "192.168.*.*"]   # 客户端来源白名单，空=不限制
        ClientDeny: ["10.1.2.3"]                     # 客户端来源黑名单，优先于 ClientAllow
        ClientIPHeader: ["X-Forwarded-For"]          # 可选：仅在前有可信代理时配置

  Site:
    - Status: true
      Name: 主站
      Identity: example
      Host: ["example.com", "www.example.com", "127.0.0.1:8080"]

      Directory:
        Root: wwwroot/example
        Virtual: ["wwwroot/shared/static", "/data/uploads"]   # 文件系统路径，不是 URL 前缀

      IndexFile: [index.html, index.md]

      Dynamic:
        PublicName: default
      Header:
        PublicName: default
      Session:
        PublicName: long
      Log:                    # 预留未实现：Level 只有 0（禁用），Directory 不生效
        Level: 0
        Directory: ""
      Forward:
        "*":
          PublicName: fallback
        "*:8080":              # 带端口的请求靠这个键兜底（"*" 只匹配不带端口的 Host）
          PublicName: fallback

      Proxy:
        api:
          PublicName: default
          Addr: 10.0.0.9:8443
          Scheme: https
          Host: api.internal
          Protocols: ["http1"]
          LocalAddr: ""
          DataTimeout: 60000
          MaxIdleConnsPerHost: 64
          TLS:                  # 上游 TLS（SitePluginTLS），文件路径相对 -RootDir
            ServerName: api.internal
            InsecureSkipVerify: false
            NextProtos: ["http/1.1"]
            CipherSuites: []
            ClientSessionCache: 64        # TLS 会话恢复缓存大小（>0 启用）
            CurvePreferences: [23, 24]    # 曲线偏好：23=P256, 24=P384, 25=P521, 29=X25519
            RootCAs: ["ssl/internal-ca.crt"]   # 自定义根证书（.cer/.crt/.pem）
        grpc:
          Protocols: ["h2c"]      # h2c 必须独占一个代理条目
          ResponseHeaderTimeout: 0
        ws:
          Protocols: ["http1"]
          DataTimeout: 300000
          HalfCloseTimeout: 30000
          DisableCompression: true
        exit:
          ProxyURL: http://user:pass@10.0.0.1:3128
          LocalAddr: 127.0.0.1   # 本地拨号 IP（不带端口时自动补 :0）
          DialTimeout: 5000

      Plugin:
        RPC:
          user:
            PublicName: default
            Status: true
            Addr: 127.0.0.1:9001
        HTTP:
          weather:
            PublicName: gateway
            Status: true
            Addr: api.weather.example.com:443
            Scheme: https
            TLS:
              ServerName: api.weather.example.com
              InsecureSkipVerify: false
              NextProtos: ["h2", "http/1.1"]
              CipherSuites: []
              ClientSessionCache: 0
              CurvePreferences: []
              RootCAs: []

      ErrorPage:
        "404": 404.html
        "403": 403.html
        "502": 502.html

    - Status: true
      Name: API 网关
      Identity: api
      Host: ["api.example.com"]
      Directory:
        Root: wwwroot/api
      IndexFile: [index.html]
      Forward:
        api.example.com:
          List:
            - Status: true
              Path: ["^/v1/(.*)$"]
              ExcludePath: ["^/v1/health$"]
              RePath: http://127.0.0.1:8081/$1
              End: true
              Proxy: api
            - Status: true
              Path: ["^/legacy/(.*)$"]
              RePath: https://legacy.example.com/$1
              RedirectCode: 308
              End: true
      Proxy:
        api:
          PublicName: default
          Protocols: ["http1"]
```

> `Public` 下的每个条目都按“字段全写、值取默认”列出（含 `PublicName: ""` 这类占位）。
> 指针字段 `TLS` 的默认值是 `nil`，所以写成 `TLS: null`；完整 TLS 写法见站点 `api` 与 `weather` 条目。

---

## 4. 子配置文件

`config.yaml` 同目录下放置以下文件会被 `ParseFiles` 自动加载：

```yaml
# example.site.yaml —— 顶层是数组；按 Identity 合并（同名替换、异名追加）
- Status: true
  Name: 子配置站点
  Identity: example          # 与主配置同名 → 整条替换
  Host: ["example.com"]
  Directory:
    Root: wwwroot/example
  IndexFile: [index.html]

- Status: true
  Name: 新站点
  Identity: blog             # 名字不同 → 追加
  Host: ["blog.example.com"]
  Directory:
    Root: wwwroot/blog
```

```yaml
# listen.yaml 不匹配规则！文件名必须是 *.listen.yaml
# example.listen.yaml —— 顶层是 map[string]Listen，同名覆盖
":9090":
  Status: true
  CS:
    PublicName: default
```

> `Site` 是**整条替换**：子配置里的站点要写全，或者只写 `PublicName` 让它继承公共模板。
> 支持的后缀：`.site.yaml`、`.site.yml`、`.listen.yaml`、`.listen.yml`（JSON/TOML 同理）。

---

## 5. 与 JSON 表达上的差异

| 场景 | JSON | YAML |
| --- | --- | --- |
| 空 map | `"Dynamic": {}` | `Dynamic: {}` |
| 空数组 | `"Allow": []` | `Allow: []` |
| 多行数组 | `["a","b"]` | `- a` + `- b`（或 `[a, b]`） |
| 数字字符串键 | `"404": "404.html"` | `"404": 404.html`（键必须加引号，否则会被当数字） |
| 布尔 | `true` | `true` / `yes` 都接受，但**统一写 `true`/`false`** |
| 空字符串 | `""` | `""`（不要写成 `~`，那是 null） |
| 注释 | 不支持 | `# ...` |
| `null` | `"X": null` | `X:` 或 `X: null` |

---

## 6. 校验

YAML 走非严格解析（未知字段被忽略）。想让它“报错”而不是“静默忽略”，用代码入口 `Config.ParseReaderYAML`
（`DisallowUnknownField`），或部署前跑一次 `go test` 里的配置解析测试。
