package vweb

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
)

// Responser 类型定义。
type Responser interface {
	Write([]byte) (int, error)                        // 写入字节
	WriteString(string) (int, error)                  // 写入字符串
	ReadFrom(io.Reader) (int64, error)                // 读取并写入
	Redirect(string, int)                             // 转向
	WriteHeader(int)                                  // 状态码
	Header() http.Header                              // 标头
	Error(string, int)                                // 错误
	Flush()                                           // 刷新缓冲
	Push(target string, opts *http.PushOptions) error // HTTP/2推送
	Hijack() (net.Conn, *bufio.ReadWriter, error)     // 劫持，能双向互相发送信息
}

// response 模本点的响应写入
type response struct {
	statusCode int                 // 状态码
	r          *http.Request       // 请求
	w          http.ResponseWriter // 响应
	td         *Dot                // 模板点
	isWrited   bool
}

// Write 写入正文
//
//	p []byte      数据
//	int           写入的长度
//	error         错误
func (T *response) Write(p []byte) (int, error) {
	T.isWrited = true
	return T.w.Write(p)
}

// WriteString 写入正文
//
//	s string      字符串
//	int           写入的长度
//	error         错误
func (T *response) WriteString(s string) (int, error) {
	T.isWrited = true
	return io.WriteString(T.w, s)
}

// ReadFrom 读取写入正文
//
//	src io.Reader	从src读取
//	int64         写入的长度
//	error         错误
func (T *response) ReadFrom(src io.Reader) (written int64, err error) {
	var (
		f, hasFlush = T.w.(http.Flusher)
		bufp        = copyBufPool.Get().(*[]byte)
		p           = *bufp
	)
	defer copyBufPool.Put(bufp)
	for {
		nr, er := src.Read(p)
		if nr > 0 {
			nw, ew := T.Write(p[:nr])
			if nw > 0 {
				written += int64(nw)
			}
			if ew != nil {
				err = ew
				break
			}
			if nr != nw {
				err = io.ErrShortWrite
				break
			}
			if hasFlush {
				f.Flush()
			}
		}
		if er != nil {
			if er != io.EOF {
				err = er
			}
			break
		}
	}
	return written, err
}

// Redirect 重定向
//
//	urlStr string 网址
//	code int      状态码
func (T *response) Redirect(urlStr string, code int) {
	T.isWrited = true
	http.Redirect(T.w, T.r, urlStr, code)
}

// Header 标头
//
//	http.Header 标头
func (T *response) Header() http.Header {
	return T.w.Header()
}

// WriteHeader 状态码
//
//	code int      状态码
func (T *response) WriteHeader(code int) {
	if T.isWrited {
		return
	}

	// 100、102、103 等中间响应不是最终响应。
	// 101 切换协议属于特殊情况，仍标记为已提交。
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		T.w.WriteHeader(code)
		return
	}

	// 先交给底层校验状态码；
	// 底层因非法状态码 panic 时，不提前污染本地提交状态。
	T.w.WriteHeader(code)
	T.statusCode = code
	T.isWrited = true
}

// Error 错误
//
//	err string    错误字符串
//	code int      状态码
func (T *response) Error(err string, code int) {
	T.isWrited = true
	http.Error(T.w, err, code)
}

// Flush 刷新缓冲
func (T *response) Flush() {
	if f, ok := T.w.(http.Flusher); ok {
		f.Flush()

		// Flush 会提交响应，后续处理链不能继续生成另一份响应。
		if T.statusCode == 0 {
			T.statusCode = http.StatusOK
		}
		T.isWrited = true
	}
}

// Push HTTP/2推送
//
//	target string			路径
//	opts *http.PushOptions	选项
//	error					错误
func (T *response) Push(target string, opts *http.PushOptions) error {
	if push, ok := T.w.(http.Pusher); ok {
		return push.Push(target, opts)
	}
	return errors.New("vweb: 不支持 http.Pusher")
}

// Hijack 劫持，能双向互相发送信息
//
//	net.Conn			连接
//	*bufio.ReadWriter	缓冲写入
//	error				错误
func (T *response) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hijack, ok := T.w.(http.Hijacker); ok {
		conn, rw, err := hijack.Hijack()
		if err != nil {
			// 劫持失败不能标记为已写入，
			// 调用方仍应能够生成正常错误响应。
			return conn, rw, err
		}

		T.isWrited = true
		return conn, rw, nil
	}
	return nil, nil, errors.New("vweb: 不支持 http.Hijacker")
}
