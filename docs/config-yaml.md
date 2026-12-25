# 完整 YAML 配置示例

> 字段含义、单位与默认值见 [config-servers.md](config-servers.md) 与 [config-sites.md](config-sites.md)；
> 加载/合并/校验规则见 [configuration.md](configuration.md)。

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
        DisableKeepAlive: false
        KeepAlivePeriod: 30000
        Linger: 0
        Delay: false
        ReadBuffer: 0
        WriteBuffer: 0

    CS:
      default:
        ReadHeaderTimeout: 10000
        IdleTimeout: 60000
        MaxHeaderBytes: 1048576
        DisableKeepAlives: false
        ShutdownConn: true
        DisableGeneralOptionsHandler: false
      https:
        PublicName: default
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
        Name: VID
        Expired: 1200           # 秒
        Size: 64
        Salt: ""
      long:
        PublicName: default
        Expired: 604800         # 7 天（秒）

    Dynamic:
      default:
        Ext: [".go", ".md"]
        Cache: true
        CacheParseTimeout: 60   # 秒；0 = 永不过期
        CacheStaticFileDir: ""
        CacheStaticTimeout: 0

    Proxy:
      default:
        Protocols: ["http1", "http2"]
        DialTimeout: 10000
        DataTimeout: 300000
        HalfCloseTimeout: 30000
        KeepAlive: 30000
        FallbackDelay: 300
        TLSHandshakeTimeout: 10000
        MaxIdleConns: 100
        MaxIdleConnsPerHost: 32
        MaxConnsPerHost: 0
        IdleConnTimeout: 90000
        ResponseHeaderTimeout: 30000
        ExpectContinueTimeout: 1000
        MaxResponseHeaderBytes: 0
        ForceAttemptHTTP2: true
        HostMode: target        # target | preserve
        XForwardedEnable: true  # 默认 false
        ErrorPageEnabled: true  # 默认 false
        MaxBodySize: 0          # 字节，0 = 不限

    Plugin:
      RPC:
        default:
          Status: true
          Addr: 127.0.0.1:9001
          Timeout: 5000
          KeepAlive: 30000
          FallbackDelay: 300
          IdeConn: 10
          Path: /_goRPC_
          MaxConn: 100
      HTTP:
        gateway:
          Status: true
          Addr: 127.0.0.1:9000
          Scheme: http
          Host: backend
          Timeout: 3000
          IdleConnTimeout: 90000
          MaxIdleConnsPerHost: 32
          ForceAttemptHTTP2: true

    Forward:
      fallback:
        List:
          - Status: true
            Path: ["^/healthz$"]
            RePath: /healthz.html
            End: true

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
      Forward:
        "*":
          PublicName: fallback

      Proxy:
        api:
          PublicName: default
          Addr: 10.0.0.9:8080
          Host: api.internal
          Protocols: ["http1"]
          DataTimeout: 60000
          MaxIdleConnsPerHost: 64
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
              NextProtos: ["h2", "http/1.1"]

      ErrorPage:
        "404": 404.html
        "500": 500.html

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

---

## 6. 校验

YAML 走非严格解析（未知字段被忽略）。想让它“报错”而不是“静默忽略”，用代码入口 `Config.ParseReaderYAML`
（`DisallowUnknownField`），或部署前跑一次 `go test` 里的配置解析测试。
