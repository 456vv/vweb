package vweb

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/456vv/vmap/v2"
)

// HandleFunc 类型定义。
type HandleFunc []func(Doter)

func (T HandleFunc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	site, _ := r.Context().Value(SiteContextKey).(*Site)
	d := &Dot{
		R:    r,
		W:    w,
		Site: site,
		ctx:  r.Context(),
	}
	defer d.Close()
	for _, f := range T {
		if f == nil {
			continue
		}
		f(d)
		if d.isWrited() {
			break
		}
	}
}

// DotContexter 类型定义。
type DotContexter interface {
	Context() context.Context        // 上下文
	WithContext(ctx context.Context) // 替换上下文
}

// Doter 可以在模本中使用的方法
type Doter interface {
	RootDir(path string) string                            // 网站的根目录
	Request() *http.Request                                // 用户的请求信息
	RequestLimitSize(l int64) *http.Request                // 请求限制大小
	Header() http.Header                                   // 标头
	Response() Responser                                   // 数据写入响应
	Session() Sessioner                                    // 用户的会话缓存
	Global() Globaler                                      // 全站缓存
	Cookie() Cookier                                       // 用户的Cookie
	Swap() *vmap.Map                                       // 信息交换
	Defer(call any, args ...any) error                     // 退回调用
	SaveStatic(path string) (wr StaticStorager, err error) // 保存为静态文件（无扩展名或以 / 结尾的目录路径自动补 index.html）
	DotContexter                                           // 上下文
}

// Dot 模板点
type Dot struct {
	R        *http.Request       // 请求
	W        http.ResponseWriter // 响应
	res      *response
	Site     *Site           // 网站配置
	exchange *vmap.Map       // 缓存映射
	ec       ExitCall        // 退回调用函数
	ctx      context.Context // 上下文
}

type StaticStorager interface {
	Write(p []byte) (n int, err error)
	Save() error
	Abort() error
}

// RootDir 网站的根目录
//
//	upath string	页面路径
//	string 			根目录
func (T *Dot) RootDir(upath string) string {
	if T.Site != nil && T.Site.RootDir != nil {
		return T.Site.RootDir(upath)
	}
	return "."
}

// Request 用户的请求信息
//
//	*http.Request 请求
func (T *Dot) Request() *http.Request {
	return T.R
}

// RequestLimitSize 请求限制大小
//
//	l int64         复制body大小
//	*http.Request   请求
func (T *Dot) RequestLimitSize(l int64) *http.Request {
	T.R.Body = http.MaxBytesReader(T.W, T.R.Body, l)
	return T.R
}

// Header 标头
//
//	http.Header   响应标头
func (T *Dot) Header() http.Header {
	return T.W.Header()
}

func (T *Dot) response() *response {
	if T.res == nil {
		if res, ok := T.W.(*response); ok {
			// 这里变动需要阅读route.go
			T.res = res
		} else {
			T.res = &response{
				w: T.W,
				r: T.R,
			}
		}
	}
	return T.res
}

func (T *Dot) isWrited() bool {
	return T.response().isWrited
}

func (T *Dot) statusCode() int {
	return T.response().statusCode
}

// Response 数据写入响应
func (T *Dot) Response() Responser {
	return T.response()
}

// Session 用户的Cookie会话缓存
func (T *Dot) Session() Sessioner {
	if T.Site == nil || T.Site.sessions == nil {
		return nil
	}
	return T.Site.sessions.Session(T.W, T.R)
}

// Sessions 用户的自己义会话缓存
func (T *Dot) Sessions() Sessionser {
	if T.Site == nil || T.Site.sessions == nil {
		return nil
	}
	return T.Site.sessions
}

// Global 全站缓存
func (T *Dot) Global() Globaler {
	if T.Site == nil || T.Site.global == nil {
		return nil
	}
	return T.Site.global
}

// Cookie 用户的Cookie
func (T *Dot) Cookie() Cookier {
	return &Cookie{
		W: T.W,
		R: T.R,
	}
}

// Swap 信息交换
func (T *Dot) Swap() *vmap.Map {
	if T.exchange == nil {
		vm := vmap.NewMap()
		T.exchange = vm
		return vm
	}
	return T.exchange
}

// Defer 在用户会话时间过期后，将被调用。
//
//		call any            函数
//		args ... any        参数或更多个函数是函数的参数
//		error                       错误
//	 例：
//		.Defer(fmt.Println, "1", "2")
//		.Defer(fmt.Printf, "%s", "汉字")
func (T *Dot) Defer(call any, args ...any) error {
	return T.ec.Defer(call, args...)
}

// Close 释放
func (T *Dot) Close() error {
	T.ec.Free()
	if T.exchange != nil {
		T.exchange.Reset()
	}
	return nil
}

// Context 上下文
//
//	context.Context 上下文
func (T *Dot) Context() context.Context {
	if T.ctx != nil {
		return T.ctx
	}
	return context.Background()
}

// WithContext 替换上下文
//
//	ctx context.Context 上下文
func (T *Dot) WithContext(ctx context.Context) {
	if ctx == nil {
		panic("nil context")
	}
	T.ctx = ctx
}

// defaultIndexFile 目录路径默认的首页文件名，与 ServerHandlerStatic 的默认页一致。
const defaultIndexFile = "index.html"

// staticPathIsDir 判断 SaveStatic 的入参是否按目录处理：
// 原始路径以分隔符结尾，或最后一段没有扩展名（如 "a/b"、"a/b/"、"a/b."）。
// 目录名本身含点时须以 "/" 结尾传入（"v1.2/"），否则会被当成文件 "v1.2"。
func staticPathIsDir(raw, clean string) bool {
	if strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, string(filepath.Separator)) {
		return true
	}
	switch filepath.Ext(filepath.Base(clean)) {
	case "", ".":
		return true
	default:
		return false
	}
}

// SaveStatic 保存为静态文件
//
//	path string 相对站点根的保存路径。以分隔符结尾或没有扩展名的按目录处理，
//	            自动补默认首页名 index.html（"blog"、"blog/" → "blog/index.html"）；
//	            其余按文件处理（"a.txt" → "a.txt"）；目录名含点时以 "/" 结尾传入（"v1.2/"）。
func (T *Dot) SaveStatic(path string) (StaticStorager, error) {
	// 1) 规范化 + 词法校验：空串/相对点、绝对路径、盘符、UNC、".." 一次收敛
	cleanPath := filepath.Clean(filepath.FromSlash(path))
	if cleanPath == "." {
		return nil, errStaticPathEmpty
	}
	if !isLocalPath(cleanPath) {
		return nil, errPathEscapesRoot
	}

	// 2) 目录路径自动补默认首页文件名（"a/b"、"a/b/" → "a/b/index.html"）
	if staticPathIsDir(path, cleanPath) {
		cleanPath = filepath.Join(cleanPath, defaultIndexFile)
	}

	// 3) 先 Abs 根目录再 Join：isLocalPath 已保证 cleanPath 不能越出根，
	//    不再需要第二次 Abs + Rel 复核
	rootAbs, err := filepath.Abs(T.RootDir(cleanPath))
	if err != nil {
		return nil, err
	}

	// 4) 解析符号链接后的真实目标（内部自带 Rel 越界校验），保留真实错误
	realStaticAbs, err := evalPathWithinRoot(rootAbs, filepath.Join(rootAbs, cleanPath))
	if err != nil {
		return nil, err
	}

	// 5) 不存在创建目录
	staticDir := filepath.Dir(realStaticAbs)
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		return nil, err
	}
	return &staticStorage{
		name:      filepath.Base(realStaticAbs),
		staticDir: staticDir,
	}, nil
}

// staticStorage 类型定义。
type staticStorage struct {
	name      string
	staticDir string
	file      *os.File
	closed    bool
	writeErr  error // 记录写入失败，禁止发布半成品
}

func (t *staticStorage) Write(p []byte) (n int, err error) {
	if t.closed {
		return 0, errors.New("static file has closed")
	}
	if t.file == nil {
		t.file, err = os.CreateTemp(t.staticDir, "*.temp")
		if err != nil {
			return 0, err
		}
	}
	n, err = t.file.Write(p)
	if err != nil || n != len(p) {
		if err == nil {
			err = io.ErrShortWrite
		}
		t.writeErr = err
	}
	return n, err
}

func (t *staticStorage) Save() error {
	if t.closed {
		return nil
	}
	t.closed = true
	if t.file == nil {
		return nil
	}
	tempPath := t.file.Name()
	closeErr := t.file.Close()
	if err := errors.Join(t.writeErr, closeErr); err != nil {
		os.Remove(tempPath)
		return err
	}
	os.Chmod(tempPath, 0o644) // 原本也忽略错误，显式标记
	if err := os.Rename(tempPath, filepath.Join(t.staticDir, t.name)); err != nil {
		os.Remove(tempPath)
		return err
	}
	return nil
}

// Abort 放弃保存：关闭并删除临时文件，不发布静态文件。
func (t *staticStorage) Abort() error {
	if t.closed {
		return nil
	}
	t.closed = true
	if t.file == nil {
		return nil
	}
	tempPath := t.file.Name()
	closeErr := t.file.Close()
	t.file = nil
	return errors.Join(closeErr, os.Remove(tempPath))
}
