# 动态模板与静态化

本文说明 `Dynamic` 段背后的实际行为：动态文件如何被识别、引擎怎么选、两级缓存各管什么、
`Dot.SaveStatic` 的语义与坑。字段表见 [config-sites.md 第 5 节](config-sites.md#5-dynamicsitedynamic)。

---

## 1. 一个动态请求的完整路径

```
请求 /blog/index.md
  │
  ├─ ① 静态化缓存优先（Dynamic.Cache && CacheStaticFileDir != ""）
  │     命中未过期文件 → 直接当静态文件下发，后续步骤全部跳过
  │
  ├─ ② 转发规则（Forward）
  │     命中即结束（重写/重定向/代理/隧道）
  │
  ├─ ③ PagePath 找文件（Root + Virtual + IndexFile）
  │     找不到 → 404（ErrorPage["404"]）
  │
  ├─ ④ 取后缀 path.Ext(...) 小写
  │     在 Dynamic.Ext 集合里 → 动态分支
  │     否则 → 静态分支（ServerHandlerStatic）
  │
  └─ ⑤ 动态分支
        MIME 封禁检查 → 动态响应头（Header.Dynamic[ext] 或 "*"）
        → siteExtendInfo.dynamicCache 取/建 ServerHandlerDynamic
        → ServerHandlerDynamic 内部再按 pagePath+mtime 缓存执行器
        → 读首行 "// 引擎名" 选引擎 → Parse → Execute
```

要点：

- **后缀只是“要不要交给动态引擎”的开关**，具体引擎由**文件首行**决定。
- `Dynamic.Ext` 的匹配是 `path.Ext`（带点、小写）与配置集合比较；配置项 `"go"` 会被自动补成 `".go"`，空串表示匹配“无扩展名文件”。
- 动态分支的默认索引文件是 **`index.go`**（`ServerHandlerDynamic` 内部 `resolvePagePath` 的 `defaultPage`），
  与静态分支的 `index.html` 不同；实际请求目录时一般由站点 `IndexFile` 显式列出（如 `["index.html", "index.md"]`）。
- 目录请求在动态分支里如果 `IndexFile` 里没有命中项，`PagePath` 阶段就已经 404 了，走不到 `index.go` 这条兜底。

---

## 2. 引擎选择：文件首行

动态文件**第一行**必须是 `// 引擎名` 形式（去掉 BOM 后判断）：

```
// yaegi
package main
...
```

| 首行 | 引擎 | 说明 |
| --- | --- | --- |
| `// yaegi` | `vweb_dynamic.Yaegi` | 解释执行 Go |
| `// yaegi2` | `vweb_dynamic.Yaegi2` | 新一代解释器 |
| `// igop` | `vweb_dynamic.Igop` | Go+ 解释器 |
| `// template` | `vweb_dynamic.Template` | `text/template` 风格 |
| `// wasm` | `vweb_dynamic.Wazero` / `Wazy` | 二选一（构建标签决定） |
| 文件头 `\0asm` | `wasm` | 直接按 WASM 魔数识别，无需首行注释 |

规则细节（`serverhandlerdynamic.go` 的 `fileFirstLine`）：

- 支持 UTF-8 BOM；BOM 会先被丢弃。
- 首行必须是 `//` 开头（trim 空白后），否则报 `vweb: The first line of the file needs to confirm the dynamic type`。
- `//` 之后为空 → `vweb: The first line of comments in the file is empty`。
- 空文件 → `vweb: The file content is empty`。
- 引擎名未知 → `vweb: the file type "xxx" does not support dynamic parsing`（来自 `dynamic.Module`）。

**注册哪些引擎由构建标签决定**（`cmd/main/internal/dynamic/*.go`）：
`dynamic_yaegi`、`dynamic_yaegi2`、`dynamic_igop`、`dynamic_template`、`dynamic_wazero`、`dynamic_wazy`，
另有 `general` 标签一次性打开全部。对应的批处理脚本在 `cmd/main/all_build_*.bat`。
`wazero` 与 `wazy` 都注册成 `"wasm"`，同时启用时后注册者覆盖前者。

> 自建集成时 `Group.Module` 必须设置，否则所有动态文件都会报 `vweb: Module is nil; cannot determine dynamic file type`。

---

## 3. 两级缓存

| 层级 | 位置 | 键 | 何时失效 |
| --- | --- | --- | --- |
| 外层（处理器缓存） | `siteExtendInfo.dynamicCache`（`vmap.Map`） | 页面路径 `pagePath` | `Dynamic.Cache=false` 时根本不缓存；配置重载且 `Directory`/`Dynamic` 变化、站点删除/关闭时整体关闭 |
| 内层（执行器缓存） | `ServerHandlerDynamic.pageCache` | `pagePath` + 文件 `mtime` | 文件 `mtime` 变化（重新解析）；处理器被 `Close` |

所以：

- **`Cache: false`**：每个请求新建一个 `ServerHandlerDynamic`，请求结束 `Close()`。内层缓存也随请求消失 —— 等于每次请求都重新读文件、重新解析、重新执行 `Parse`。
- **`Cache: true`**：处理器常驻，内层执行器按 `mtime` 复用，只有文件被改过才重新解析。
- **`CacheParseTimeout`** 只作用于**外层**：到点后调用 `d.Close()` 释放整个处理器（含内层执行器），下次请求重建。
  命中时如果剩余 TTL 不足一半会续期；`0` 表示不登记 TTL。
- **`CacheStaticTimeout`** 只作用于**静态化缓存文件**（按 `mtime` 判断），与上面的缓存无关。

> 结论：想让“改文件立即生效”又不想牺牲性能，保留 `Cache: true` 即可 —— 内层按 `mtime` 自动失效。
> `CacheParseTimeout` 更多是用来兜住“解释器内存占用随页面数量增长”的问题。

### 3.1 并发的正确性保证

- 同一 `pagePath` 的解析由 `pathLocks` 串行化（引用计数锁），避免并发重复解析。
- 请求全程持 `dynamicMu` 读锁，关闭/淘汰路径需要升级写锁后才 `Close()`，因此不会出现“取到 handler 又被关闭”导致 503/500。
- `closeDynamicCache` 用 `TryLock` + 5s 超时：等待在途请求超时会打印
  `vweb: closeDynamicCache 等待在途动态请求超时，本轮放弃关闭（下轮热更新重试）` 并放弃本轮关闭，避免死锁。

### 3.2 输出缓冲与错误状态码

- 模板输出先写进一个 `bytes.Buffer`，执行成功后**只有在模板没有自己写响应**（`Dot.Response()` / `W.WriteHeader` 都没被调用）时才把缓冲区写到 `ResponseWriter`。
  所以：**要么让模板把结果写进传入的输出流（推荐），要么自己用 `Dot.Response()` 写，不要两边都写**（两边都写时缓冲区内容会被丢弃）。
- 执行期间 panic 会被 `recover` 成错误并打印堆栈到日志，不会打挂进程。
- 状态码映射（`ServerHandlerDynamic.ServeHTTP`）：

| 错误 | 响应 |
| --- | --- |
| 处理器已关闭（`errHandlerClosed`） | `503 Service Unavailable` |
| 根路径非法（`errInvalidRootPath`） | `500` + 错误文本 |
| 文件不存在 / 路径穿越 / 非法文件路径 | `404` + 错误文本 |
| 无权限 / 符号链接失败 / 路径逃出根 | `403 Forbidden` |
| 其它（解析失败、首行非法、引擎未知、执行出错） | `500` + 仅状态文本（明细只进日志） |

> 动态分支的 4xx/5xx **都不会走 `Site.ErrorPage`**；客户端拿到的只有状态文本，排查请看 `Group.ErrorLog`。

---

## 4. 静态化（`CacheStaticFileDir` + `Dot.SaveStatic`）

### 4.1 读取侧（命中缓存）

`server.go` 的静态化分支：

```go
if conf.Dynamic.Cache && conf.Dynamic.CacheStaticFileDir != "" {
    uPath := r.URL.Path
    cDir  := conf.Dynamic.CacheStaticFileDir
    if !filepath.IsAbs(cDir) {
        uPath = path.Join("/", cDir, uPath)   // 先拼成虚拟路径
        cDir  = rootDir(uPath)                // 再交给 Directory.RootDir 解析（Virtual 生效）
    }
    if fi, p, err := vweb.PagePath(cDir, uPath, conf.IndexFile); err == nil {
        if CacheStaticTimeout <= 0 || fi.ModTime().Add(seconds).After(now) {
            // 命中：直接发这个文件
        }
    }
}
```

要点：

- **只有 `Dynamic.Cache: true` 时才读静态化缓存**（`Cache=false` 时这段完全不执行，即使配了目录）。
- 相对路径经 `path.Join("/", dir, 请求路径)` 后再走 `Directory.RootDir`，所以**同样受 `Virtual` 影响**。
- 命中后 `RootPath`/`PagePath` 被替换成缓存文件，**`Header.Static` 的响应头照常生效**（走 `ServerHandlerStatic`）。
- 缓存命中**优先于转发规则**（见 [config-sites.md 第 2 节](config-sites.md#规则顺序与命中逻辑servergo-的-servehttp)）。
- `CacheStaticTimeout <= 0` 表示永不过期。

### 4.2 写入侧（`Dot.SaveStatic`）

```go
// 模板内（Dot 上下文）
wr, err := d.SaveStatic("blog/")   // 以 / 结尾或末段无扩展名 → 自动补 index.html
if err != nil { /* 处理 */ }
if _, err := wr.Write(body); err != nil {
    wr.Abort()      // 丢弃临时文件，不发布半成品
    return
}
wr.Save()           // CreateTemp + 同目录 Rename 原子提交
```

| 入参 | 实际写入（相对站点 `Root`） |
| --- | --- |
| `"blog/"` | `blog/index.html` |
| `"blog"` | `blog/index.html`（末段无扩展名，按目录处理） |
| `"a.txt"` | `a.txt` |
| `"v1.2/"` | `v1.2/index.html`（目录名含点必须带 `/`，否则当成文件 `v1.2`） |
| `""` / `"."` | 报错 `vweb: static path is empty` |
| `"../x"` / `"/abs"` / `"C:\\x"` / `"//srv/x"` | 报错 `vweb: path escapes root` |

要点：

- **路径相对站点 `Root`，不会自动加 `CacheStaticFileDir` 前缀**。要让下次请求命中静态化缓存，模板里必须自己带上目录名，
  例如 `d.SaveStatic("public" + r.URL.Path)`，或在站点侧把 `CacheStaticFileDir` 设为 `"."`。
- 目录不存在会自动 `MkdirAll(0755)`。
- 写入使用 `os.CreateTemp(dir, "*.temp")` + `Rename`，因此**同一目录必须在同一文件系统**（跨挂载点 Rename 会失败）。
- `Save()` 之前任何一次 `Write` 失败都会记录错误，`Save()` 直接返回错误、不发布文件。
- **一次都没 `Write` 就 `Save()`**：不创建任何文件，返回 `nil`（静默成功，别指望它清空旧文件）。
- 发布后文件权限被 `Chmod(0o644)`；`Save()`/`Abort()` 都是幂等的（重复调用返回 `nil`）。
- 安全校验：`isLocalPath`（拒绝绝对路径/盘符/UNC/`..`）+ `evalPathWithinRoot`（解析符号链接与 Windows 目录联接后重新校验）。
  站点 `Root` 内的符号链接如果指向根外，写入会被拒绝。

### 4.3 典型配置

```json
"Dynamic": {
  "Ext": [".md", ".go"],
  "Cache": true,
  "CacheParseTimeout": 0,
  "CacheStaticFileDir": "public",
  "CacheStaticTimeout": 3600
}
```

```go
// 模板里：/blog/post1 渲染完写 public/blog/post1/index.html
wr, err := d.SaveStatic("public" + d.Request().URL.Path + "/")
```

---

## 5. 请求上下文（`Dot`）与配置相关的部分

| 方法 | 说明 | 受哪个配置影响 |
| --- | --- | --- |
| `d.Request()` | `*http.Request` | — |
| `d.Response()` / `d.Header()` | 响应写入器/响应头 | `Header.Dynamic` 已先行写入，可直接改 |
| `d.RootDir(upath)` | 站点根目录解析（含 `Virtual`） | `Directory` |
| `d.Session()` | 会话（首次调用会写 `Set-Cookie`） | `Session` |
| `d.Sessions()` | 会话管理器（新建/查询/删除） | `Session` |
| `d.Global()` | 站点级全局缓存 | — |
| `d.Cookie()` | Cookie 读写 | — |
| `d.Swap()` | 请求内交换 Map | — |
| `d.SaveStatic(path)` | 静态化写入 | `Directory.Root` |
| `d.RequestLimitSize(n)` | 用 `http.MaxBytesReader` 限制请求体 | — |

> `d.Session()` 在 `Session.Name` 为空时返回 `nil`（配置层默认会补 `VID`，所以正常不会为空）。

---

## 6. 常见问题

| 现象 | 原因 |
| --- | --- |
| 动态文件被当成文本直接下载 | `Dynamic.Ext` 没配这个后缀（`Ext` 空 = 无动态文件） |
| `500` + `The first line of the file needs to confirm the dynamic type` | 首行不是 `// 引擎名` |
| `500` + `the file type "xxx" does not support dynamic parsing` | 首行引擎名拼错，或构建时没启用该引擎的标签 |
| `500` + `Module is nil` | 自建集成忘了设置 `Group.Module` |
| 改了模板不生效 | `CacheParseTimeout` 到期前的处理器仍在用旧文件？不会——内层按 `mtime` 失效；真正的原因通常是命中了**静态化缓存**（`CacheStaticFileDir`） |
| 静态化文件永远不更新 | `SaveStatic` 写入的路径和读取侧拼出来的路径不一致（少了 `CacheStaticFileDir` 前缀） |
| 500 内容只有状态文本 | 动态分支不读 `Site.ErrorPage`，内部明细只进日志（`Group.ErrorLog`） |
| 目录请求 404 | `IndexFile` 里没有该目录下的默认页（动态分支的 `index.go` 兜底在 `PagePath` 之后，走不到） |
