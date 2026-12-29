# vweb 文档

本目录是 `vweb` 的使用文档。原 `server/config/` 目录下的 `*.md`（`config.json.md`、`config.yaml.md`、`config.toml.md`）已迁移到此处并重写，旧文件不再保留，请以本目录内容为准。

## 文档索引

| 文档 | 内容 | 适合谁 |
| --- | --- | --- |
| [configuration.md](configuration.md) | **配置总纲**：加载流程、事务性、子配置、公共模板引用与合并规则、热重载、校验粒度、**废弃字段表**、常见坑 | 先读这一篇 |
| [config-servers.md](config-servers.md) | `Servers` 段逐字段参考：`CC`（TCP 连接）、`CS`（http.Server）、`TLS`、`Listen` | 调端口 / 超时 / 证书 |
| [config-sites.md](config-sites.md) | `Sites` 段逐字段参考：站点、`Forward`、`Proxy`、`Plugin`、`Dynamic`、`Header`、`Session`、`Connect` | 调站点 / 反代 / 插件 / 会话 |
| [dynamic.md](dynamic.md) | 动态模板：后缀与引擎、文件首行约定、两级缓存、静态化与 `Dot.SaveStatic` | 写动态页 / 做静态化 |
| [runtime.md](runtime.md) | 启动参数（`-RootDir` 等）、`Group` 运行时选项、自动证书、`Start`/`Close` 顺序、信号语义 | 部署 / 自建集成 |
| [config-json.md](config-json.md) | 完整 JSON 示例（带说明） | 用 JSON 部署 |
| [config-yaml.md](config-yaml.md) | 完整 YAML 示例（含 YAML 雷区） | 用 YAML 部署 |
| [config-toml.md](config-toml.md) | 完整 TOML 示例（含 TOML 写法差异） | 用 TOML 部署 |
| [../readme.md](../readme.md) | 项目总览、程序结构、API 用法、开发与构建 | 首次接触项目 |

## 单位与默认值速查（最容易踩错的地方）

vweb 的时间字段**不是统一单位**，按所属结构体划分：

| 结构体 | 字段举例 | 单位 | 说明 |
| --- | --- | --- | --- |
| `Conn`（`Servers.Public.CC`） | `Deadline`、`WriteDeadline`、`ReadDeadline`、`KeepAlivePeriod` | **毫秒** | `Linger` 是**秒** |
| `Server`（`Servers.Public.CS`） | `ReadTimeout`、`WriteTimeout`、`ReadHeaderTimeout`、`IdleTimeout` | **毫秒** | `MaxHeaderBytes` 是**字节** |
| `SitePlugin`（RPC/HTTP 插件） | `Timeout`、`KeepAlive`、`FallbackDelay`、`TLSHandshakeTimeout`、`IdleConnTimeout`、`ResponseHeaderTimeout`、`ExpectContinueTimeout` | **毫秒** | `MaxResponseHeaderBytes`、`MaxBodySize` 是**字节** |
| `SiteProxy`（上游出口） | `DialTimeout`、`DataTimeout`、`HalfCloseTimeout`、`KeepAlive`、`FallbackDelay`、`TLSHandshakeTimeout`、`IdleConnTimeout`、`ResponseHeaderTimeout`、`ExpectContinueTimeout` | **毫秒** | `MaxBodySize`、`MaxResponseHeaderBytes`、缓冲区是**字节** |
| `SiteSession` | `Expired` | **秒** | 默认 20 分钟 = `1200` |
| `SiteDynamic` | `CacheParseTimeout`、`CacheStaticTimeout` | **秒** | `0` 语义特殊，见文档 |
| `SiteHeaderType` | `PageExpired` | **秒** | 生成 `Cache-Control: max-age` |
| `SiteProxy.MaxBodySize` | — | **字节** | `0` = 不限 |

三条通用约定：

1. **`0` 通常表示“用库/系统的默认值”，不是“不限”**。少数例外会单独标注（如 `MaxBodySize: 0` 表示不限、`DataTimeout: 0` 表示 5 分钟）。
2. **负数只对少数字段有意义**（`-1` 表示“不限/关闭”），绝大多数字段收到负数会按 `0` 处理。具体见各字段说明。
3. **`Status` 默认是 `false`**。`Listen`、`Site`、`SitePlugin`、`SiteForward`、`SiteConnect` 都需要显式写 `true` 才会生效——**漏写 `Status` 是最常见的“配置没生效”原因**。

## 快速开始

```bash
# 1) 最小可运行配置（JSON）
#    监听 :8080 + 一个静态站点
{
  "Servers": {
    "Listen": { ":8080": { "Status": true } }
  },
  "Sites": {
    "Site": [
      {
        "Status": true,
        "Identity": "example",
        "Host": ["example.com:8080", "127.0.0.1:8080"],
        "Directory": { "Root": "wwwroot" },
        "IndexFile": ["index.html"]
      }
    ]
  }
}

# 2) 启动（不带任何参数时只打印帮助后退出）
./vweb -RootDir=/opt/vweb -ConfigFile=config.json -LogFile=error.log
```

> `Directory.Root` 的相对路径是相对**进程工作目录**（即 `-RootDir`，程序启动时会 `chdir` 过去）。
> 监听 `:8080` 时请求的 `Host` 会带 `:8080`，所以 `Host` 必须写 `"example.com:8080"`（`"*"` 只匹配单标签主机，覆盖不到这类 Host）。
> 详见 [config-sites.md 的 `Host` 匹配规则](config-sites.md#host-匹配规则详解)。

## 读文档的顺序建议

1. 只想起个站 → 看上面的快速开始 + [config-json.md](config-json.md) 第 1 节。
2. 配置“写了没生效” → [configuration.md](configuration.md) 第 6 节（废弃字段表）+ 第 7 节（常见坑）。
3. 调超时/证书/端口 → [config-servers.md](config-servers.md)。
4. 做反代 / 隧道 / CONNECT 网关 → [config-sites.md](config-sites.md) 第 2、3、9 节。
5. 写动态页或静态化 → [dynamic.md](dynamic.md)。
6. 部署（工作目录、日志、证书、信号）→ [runtime.md](runtime.md)。
