package vweb

import (
	"net/http"
	"net/textproto"
	"path"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"
)

// Cookier 类型定义。
type Cookier interface {
	ReadAll() map[string]string                                                                  // 读取所有
	RemoveAll()                                                                                  // 删除所用
	Get(name string) string                                                                      // 读取
	Add(name, value, path, domain string, maxAge int, secure, only bool, sameSite http.SameSite) // 增加
	Del(name string)                                                                             // 删除
}

// Cookie 类型定义。
type Cookie struct {
	R *http.Request       // 请求
	W http.ResponseWriter // 响应
}

// ReadAll 读出所有Cookie
//
//	map[string]string        读取出所有Cookie
func (c *Cookie) ReadAll() map[string]string {
	cookie := make(map[string]string)
	httpCookie := c.R.Cookies()
	for _, v := range httpCookie {
		cookie[v.Name] = v.Value
	}
	return cookie
}

// RemoveAll 移除所有Cookie
func (c *Cookie) RemoveAll() {
	httpCookie := c.R.Cookies()
	for _, v := range httpCookie {
		c.Del(v.Name)
	}
}

// Get 读取Cookie，如果不存在返回空字符
//
//	name string     指定名称读取的Cookie
//	string          返回值
func (c *Cookie) Get(name string) string {
	httpCookie, err := c.R.Cookie(name)
	if err != nil {
		return ""
	}
	return httpCookie.Value
}

// Add 增加,写入一条Cookie，可以写入多条Cookie保存至浏览器
func (c *Cookie) Add(name, value, path, domain string, maxAge int, secure, only bool, sameSite http.SameSite) {
	// 空名无意义，直接忽略（避免无 Header 写入）
	if name == "" {
		return
	}
	// path 为空时默认 "/"，让 Cookie 全站可见
	if path == "" {
		path = "/"
	}
	// SameSite 白名单：Default/Lax/Strict/None 之外归到 Default
	switch sameSite {
	case http.SameSiteDefaultMode, http.SameSiteLaxMode, http.SameSiteStrictMode, http.SameSiteNoneMode:
		// ok
	default:
		sameSite = http.SameSiteDefaultMode
	}
	if sameSite == http.SameSiteNoneMode {
		secure = true // 现代浏览器要求 SameSite=None 必须配 Secure，否则丢弃
	}

	cookie := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		Domain:   domain,
		MaxAge:   maxAge, // 秒；负数=立即删除
		Secure:   secure,
		HttpOnly: only,
		SameSite: sameSite,
	}
	// cookie.String() 在名称非法时返回空串；空串写进响应头会产生无意义的 Set-Cookie。
	if s := cookie.String(); s != "" {
		c.W.Header().Add("Set-Cookie", s)
	}
}

// Del 删除，删除指定的Cookie
//
//	name string            名称
func (c *Cookie) Del(name string) {
	// MaxAge<0 会让浏览器立即删除；同时显式清空 value/path/domain 便于覆盖同名 Cookie。
	c.Add(name, "", "/", "", -1, false, false, http.SameSiteDefaultMode)

	if c.R == nil || c.R.URL == nil {
		return
	}
	// 除 Path=/ 外，再按当前请求目录删一次。
	dir := path.Dir(c.R.URL.Path)
	if dir != "" && dir != "/" && dir != "." {
		c.Add(name, "", dir, "", -1, false, false, http.SameSiteDefaultMode)
	}
}

func readCookies(h http.Header, filter string) []*http.Cookie {
	lines := h["Cookie"]
	if len(lines) == 0 {
		return []*http.Cookie{}
	}

	cookies := make([]*http.Cookie, 0, len(lines)+strings.Count(lines[0], ";"))
	for _, line := range lines {
		line = textproto.TrimString(line)

		var part string
		for len(line) > 0 {
			if splitIndex := strings.Index(line, ";"); splitIndex >= 0 {
				part, line = line[:splitIndex], line[splitIndex+1:]
			} else {
				part, line = line, ""
			}
			part = textproto.TrimString(part)
			if len(part) == 0 {
				continue
			}
			name, val := part, ""
			if j := strings.Index(part, "="); j >= 0 {
				name, val = name[:j], name[j+1:]
			}
			if !isCookieNameValid(name) {
				continue
			}
			if filter != "" && filter != name {
				continue
			}
			val, ok := parseCookieValue(val, true)
			if !ok {
				continue
			}
			cookies = append(cookies, &http.Cookie{Name: name, Value: val})
		}
	}
	return cookies
}

// 从 Header 解析全部 Set-Cookie 为 []Cookie。
func readSetCookies(h http.Header) []*http.Cookie {
	cookieCount := len(h["Set-Cookie"])
	if cookieCount == 0 {
		return []*http.Cookie{}
	}
	cookies := make([]*http.Cookie, 0, cookieCount)
	for _, line := range h["Set-Cookie"] {
		parts := strings.Split(textproto.TrimString(line), ";")
		if len(parts) == 1 && parts[0] == "" {
			continue
		}
		parts[0] = textproto.TrimString(parts[0])
		j := strings.Index(parts[0], "=")
		if j < 0 {
			continue
		}
		name, value := parts[0][:j], parts[0][j+1:]
		if !isCookieNameValid(name) {
			continue
		}
		value, ok := parseCookieValue(value, true)
		if !ok {
			continue
		}
		c := &http.Cookie{
			Name:  name,
			Value: value,
			Raw:   line,
		}

		for i := 1; i < len(parts); i++ {
			parts[i] = textproto.TrimString(parts[i])
			if len(parts[i]) == 0 {
				continue
			}

			attr, val := parts[i], ""
			if j := strings.Index(attr, "="); j >= 0 {
				attr, val = attr[:j], attr[j+1:]
			}
			lowerAttr := strings.ToLower(attr)
			val, ok = parseCookieValue(val, false)
			if !ok {
				c.Unparsed = append(c.Unparsed, parts[i])
				continue
			}
			switch lowerAttr {
			case "samesite":
				lowerVal := strings.ToLower(val)
				switch lowerVal {
				case "lax":
					c.SameSite = http.SameSiteLaxMode
				case "strict":
					c.SameSite = http.SameSiteStrictMode
				case "none":
					c.SameSite = http.SameSiteNoneMode
				default:
					c.SameSite = http.SameSiteDefaultMode
				}
				continue
			case "secure":
				c.Secure = true
				continue
			case "httponly":
				c.HttpOnly = true
				continue
			case "domain":
				c.Domain = val
				continue
			case "max-age":
				secs, err := strconv.Atoi(val)
				if err != nil || secs != 0 && val[0] == '0' {
					break
				}
				if secs <= 0 {
					secs = -1
				}
				c.MaxAge = secs
				continue
			case "expires":
				c.RawExpires = val
				exptime, err := time.Parse(time.RFC1123, val)
				if err != nil {
					exptime, err = time.Parse("Mon, 02-Jan-2006 15:04:05 MST", val)
					if err != nil {
						c.Expires = time.Time{}
						break
					}
				}
				c.Expires = exptime.UTC()
				continue
			case "path":
				c.Path = val
				continue
			}
			c.Unparsed = append(c.Unparsed, parts[i])
		}
		cookies = append(cookies, c)
	}
	return cookies
}

func parseCookieValue(raw string, allowDoubleQuote bool) (string, bool) {
	if allowDoubleQuote && len(raw) > 1 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		raw = raw[1 : len(raw)-1]
	}
	for i := 0; i < len(raw); i++ {
		if !validCookieValueByte(raw[i]) {
			return "", false
		}
	}
	return raw, true
}

func isCookieNameValid(raw string) bool {
	if raw == "" {
		return false
	}
	return strings.IndexFunc(raw, isNotToken) < 0
}

func isNotToken(r rune) bool {
	return !httpguts.IsTokenRune(r)
}

func validCookieValueByte(b byte) bool {
	return 0x20 <= b && b < 0x7f && b != '"' && b != ';' && b != '\\'
}
