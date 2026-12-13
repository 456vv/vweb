package vweb

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"
)

// HandleRouter 路由注册入口。
// Route 自身与 Method 返回的视图都实现该接口。
type HandleRouter interface {
	Func(url string, handler func(w http.ResponseWriter, r *http.Request))
	Dot(url string, handler ...func(Doter))
	Handle(url string, handler http.Handler)
}

// Router 路由注册与匹配。
type Router interface {
	HandleRouter
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}

// routePathPlaceholder 定义了路由路径的结构和占位符信息
type routePathPlaceholder struct {
	pathSegments  []string       // 路径的各个片段，可能包含占位符，如 "b{id}b"
	isDir         bool           // 如果路径以 '/' 结尾，表示这是一个目录
	isRegexp      bool           // 如果路径包含正则表达式，表示这是一个正则匹配的路由
	pathRegex     *regexp.Regexp // 路径的正则表达式
	isSymbol      bool           // 如果路径包含通配符，表示这是一个通配符匹配的路由
	isPlaceholder bool           // 如果路径包含占位符，表示这是一个占位符匹配的路由
	method        string         // 绑定的 HTTP 方法，空表示任意方法（global 表）
	handle        http.Handler
	// 预解析的占位符段，避免每次请求重复解析，提升性能
	parsedParts [][]segmentPart
	// 原始注册的 url，用于 list 中删除定位
	url string
}

// routeTable 一张独立的匹配表：精确表 + 有序模式列表。
// 每个 HTTP 方法一张，global 表作为所有方法的兜底。
type routeTable struct {
	exact sync.Map // 路由表 map[string]*routePathPlaceholder，精确匹配走此表
	list  []*routePathPlaceholder
	mu    sync.RWMutex // 保护 list 的并发读写
}

// Route 类型定义。
type Route struct {
	HandlerDefault http.HandlerFunc // 错误访问处理
	global         routeTable       // 未绑定 HTTP 方法的路由，所有方法的兜底
	methods        sync.Map         // map[string]*routeTable，按需懒创建
	siteMan        *SiteMan
}

// methodRouter 绑定到某个 HTTP 方法的路由视图。
// 只保存父表指针与方法名，注册时才真正建表，请求期零开销。
type methodRouter struct {
	route  *Route
	method string
}

// normalizeMethod 规范化 HTTP 方法名。
// 大小写不敏感；""、"*"、"ANY" 表示不限定方法（走 global 表）。
func normalizeMethod(m string) string {
	switch m = strings.ToUpper(strings.TrimSpace(m)); m {
	case "", "*", "ANY":
		return ""
	}
	return m
}

// Method 返回绑定了 HTTP 方法（如 "GET"、"POST"）的路由注册入口。
//
// 注册在该入口下的路由只匹配对应请求方法；未命中时再回落到 global 表。
// 方法名不区分大小写，"*"、""、"ANY" 等价于 global 表。
//
//	route.Method(http.MethodGet).Func("/user/{id}", getHandler)
//	route.Method("POST").Dot("/user", postHandler)
func (T *Route) Method(m string) HandleRouter {
	return &methodRouter{route: T, method: normalizeMethod(m)}
}

// Func 绑定处理函数，匹配的网址支持正则，这说明你要严格的检查。
//
//	url string                                          网址，支持正则匹配
//	handler func(w ResponseWriter, r *Request)    		处理函数
func (M *methodRouter) Func(url string, handler func(w http.ResponseWriter, r *http.Request)) {
	M.route.setFunc(M.method, url, handler)
}

// Dot 注册路径与 Handler。
func (M *methodRouter) Dot(url string, handler ...func(Doter)) {
	M.route.setDot(M.method, url, handler...)
}

// Handle 注册路径与 http.Handler。
func (M *methodRouter) Handle(url string, handler http.Handler) {
	M.route.setHandle(M.method, url, handler)
}

// SetSiteMan 设置站点管理，将会携带在请求上下文中
// siteMan *SiteMan	站点
func (T *Route) SetSiteMan(siteMan *SiteMan) {
	T.siteMan = siteMan
}

// Func 绑定处理函数，匹配的网址支持正则，这说明你要严格的检查。
//
//	url string                                          网址，支持正则匹配
//	handler func(w ResponseWriter, r *Request)    		处理函数
func (T *Route) Func(url string, handler func(w http.ResponseWriter, r *http.Request)) {
	T.setFunc("", url, handler)
}

// Dot 注册路径与 Handler。
func (T *Route) Dot(url string, handler ...func(Doter)) {
	T.setDot("", url, handler...)
}

// Handle 注册路径与 http.Handler。
func (T *Route) Handle(url string, handler http.Handler) {
	T.setHandle("", url, handler)
}

// setFunc 注册 http 处理函数，handler 为 nil 时删除注册。
func (T *Route) setFunc(method, url string, handler func(w http.ResponseWriter, r *http.Request)) {
	if handler == nil {
		T.removeHandle(method, url)
		return
	}
	T.addHandle(method, url, http.Handler(http.HandlerFunc(handler)))
}

// setDot 注册 Dot 处理函数，handler 为空或首个元素为 nil 时删除注册。
func (T *Route) setDot(method, url string, handler ...func(Doter)) {
	if len(handler) == 0 || handler[0] == nil {
		T.removeHandle(method, url)
		return
	}
	T.addHandle(method, url, http.Handler(HandleFunc(handler)))
}

// setHandle 注册 http.Handler，handler 为 nil 时删除注册。
func (T *Route) setHandle(method, url string, handler http.Handler) {
	if handler == nil {
		T.removeHandle(method, url)
		return
	}
	T.addHandle(method, url, handler)
}

// table 返回方法对应的路由表；method 为空返回 global 表。
// create 为 true 且表不存在时懒创建：零值 Route 即可直接注册，
// 并发首次注册通过 LoadOrStore 保证只创建一张表，不会丢注册。
func (T *Route) table(method string, create bool) *routeTable {
	if method == "" {
		return &T.global
	}
	if v, ok := T.methods.Load(method); ok {
		return v.(*routeTable)
	}
	if !create {
		return nil
	}
	t := new(routeTable)
	if v, loaded := T.methods.LoadOrStore(method, t); loaded {
		return v.(*routeTable)
	}
	return t
}

// removeHandle 从指定方法的路由表删除指定 URL 的注册。
func (T *Route) removeHandle(method, url string) {
	if tbl := T.table(method, false); tbl != nil {
		tbl.remove(url)
	}
}

// addHandle 向指定方法的路由表写入一条路由。
func (T *Route) addHandle(method, url string, handle http.Handler) {
	pathPlaceholder := &routePathPlaceholder{
		isDir:        strings.HasSuffix(url, "/"),
		pathSegments: strings.Split(url, "/"),
		method:       method,
		handle:       handle,
		url:          url,
	}

	if strings.HasPrefix(url, "^") || strings.HasSuffix(url, "$") {
		pathRegex, err := regexp.Compile(url)
		if err != nil {
			panic("invalid regular expression: " + url + "\n" + err.Error())
		}
		pathRegex.Longest()
		pathPlaceholder.isRegexp = true
		pathPlaceholder.pathRegex = pathRegex
	} else if strings.ContainsAny(url, "[]*?\\") {
		pathPlaceholder.isSymbol = true
	} else if strings.ContainsAny(url, "{}") {
		pathPlaceholder.isPlaceholder = true
		// 预解析每个段的占位符结构，请求时只做匹配，不再解析语法
		pathPlaceholder.parsedParts = make([][]segmentPart, len(pathPlaceholder.pathSegments))
		for i, seg := range pathPlaceholder.pathSegments {
			if strings.Contains(seg, "{") || strings.Contains(seg, "}") {
				parts, ok := parsePlaceholderSegment(seg)
				if !ok {
					panic("invalid placeholder segment: " + seg)
				}
				pathPlaceholder.parsedParts[i] = parts
			}
		}
	}

	T.table(method, true).store(pathPlaceholder)
}

// store 写入或覆盖一条路由。
func (t *routeTable) store(p *routePathPlaceholder) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// 精确路径直接存 sync.Map，模式路径同时维护有序列表以保证匹配顺序确定
	t.exact.Store(p.url, p)
	for i, old := range t.list {
		if old != nil && old.url == p.url {
			next := make([]*routePathPlaceholder, len(t.list))
			copy(next, t.list)
			next[i] = p
			t.list = next
			return
		}
	}
	t.list = append(t.list, p)
}

// remove 删除一条路由。
func (t *routeTable) remove(url string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.exact.Delete(url)
	if len(t.list) == 0 {
		return
	}
	removed := false
	newList := make([]*routePathPlaceholder, 0, len(t.list))
	for _, p := range t.list {
		if p != nil && p.url == url {
			removed = true
			continue
		}
		newList = append(newList, p)
	}
	if !removed {
		return
	}
	// 保留尾部空位让旧 slice header 保持 len==cap 的语义无关紧要，
	// 关键是不复用原底层数组，避免与正在遍历的快照数据竞争。
	t.list = newList
}

// lookup 在表中匹配 userPath。
// 命中返回处理函数；占位符路由还会返回提取到的路径参数（其余路由为 nil）。
func (t *routeTable) lookup(userPath string) (http.Handler, map[string]string, bool) {
	// 1. 精确匹配（O(1)）
	if v, ok := t.exact.Load(userPath); ok {
		pathPlaceholder := v.(*routePathPlaceholder)
		// 只有当该条目本身不是模式路由时才直接命中；模式路由即使 key 相同也走下面逻辑
		if !pathPlaceholder.isRegexp && !pathPlaceholder.isSymbol && !pathPlaceholder.isPlaceholder {
			return pathPlaceholder.handle, nil, true
		}
	}

	// 2. 模式匹配：按注册顺序遍历 list，保证确定性
	isDir := strings.HasSuffix(userPath, "/")

	t.mu.RLock()
	list := t.list
	t.mu.RUnlock()

	// 仅当遍历到占位符路由时才切分一次，并在同一次请求内缓存复用。
	var filteredUserSegments []string
	segmentsReady := false

	for _, pathPlaceholder := range list {
		if pathPlaceholder == nil {
			continue
		}

		// 正则表达式本身决定是否匹配尾斜杠。
		// 例如 "^/items/.*/$" 的注册字符串以 "$" 结尾，
		// 不能用字符串是否以 "/" 结尾来判断其目录性。
		if pathPlaceholder.isRegexp {
			if pathPlaceholder.pathRegex.MatchString(userPath) {
				return pathPlaceholder.handle, nil, true
			}
			continue
		}

		// 目录性必须一致
		if pathPlaceholder.isDir != isDir {
			continue
		}

		if pathPlaceholder.isSymbol {
			if matched, _ := path.Match(pathPlaceholder.url, userPath); matched {
				return pathPlaceholder.handle, nil, true
			}
			continue
		}

		if pathPlaceholder.isPlaceholder {
			// 仅在真正需要时切分，且整个请求生命周期内只切一次。
			if !segmentsReady {
				filteredUserSegments = strings.Split(userPath, "/")
				segmentsReady = true
			}
			if param, ok := parsePathParamsPreparsed(filteredUserSegments, pathPlaceholder.pathSegments, pathPlaceholder.parsedParts); ok {
				return pathPlaceholder.handle, param, true
			}
			continue
		}

		// 纯文字但因某种原因进入 list 的路径（理论上不应出现）
		if pathPlaceholder.url == userPath {
			return pathPlaceholder.handle, nil, true
		}
	}

	return nil, nil, false
}

// serve 在 tbl 中匹配并执行，返回是否已处理该请求。
// tbl 为 nil（该请求方法没有任何注册）时直接返回 false。
func (T *Route) serve(tbl *routeTable, w http.ResponseWriter, r *http.Request, userPath string) bool {
	if tbl == nil {
		return false
	}
	handle, params, ok := tbl.lookup(userPath)
	if !ok {
		return false
	}
	if params != nil {
		r = r.WithContext(context.WithValue(r.Context(), URLParamsContextKey, params))
	}
	handle.ServeHTTP(w, r)
	return true
}

// ServeHTTP 服务HTTP
//
//	w ResponseWriter    响应
//	r *Request          请求
func (T *Route) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// CONNECT 的 Host 是隧道目标（authority），不是本站 vhost，无法按 Host 选站。
	// 这类请求直接交给 HandlerError（server 层据此实现 CONNECT 网关）；
	// 未设置 HandlerError 时保持旧行为：按下面"找不到 Host 就断开"处理。
	if T.siteMan != nil && T.HandlerDefault != nil && r.Method == http.MethodConnect && r.URL.Path == "" {
		r = r.WithContext(context.WithValue(ctx, RouterContextKey, Router(T)))
		T.HandlerDefault.ServeHTTP(w, r)
		return
	}
	// 存在站点管理，检查host读取站点
	if T.siteMan != nil {
		//** 检查Host是否存在
		site, ok := T.siteMan.Get(r.Host)
		if !ok {
			// 如果在站点集中没有找到存在的Host，则关闭连接。
			hj, ok := w.(http.Hijacker)
			if !ok {
				// 500 服务器遇到了意料不到的情况，不能完成客户的请求。
				http.Error(w, "Not supported Hijacker", http.StatusInternalServerError)
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				// 500 服务器遇到了意料不到的情况，不能完成客户的请求。
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			// 直接关闭连接
			defer conn.Close()
			return
		}
		ctx = context.WithValue(ctx, SiteContextKey, site)
	}

	ctx = context.WithValue(ctx, RouterContextKey, Router(T))
	r = r.WithContext(ctx)

	userPath := r.URL.Path

	// 1. 先匹配与请求方法绑定的路由表
	method := normalizeMethod(r.Method)
	if T.serve(T.table(method, false), w, r, userPath) {
		return
	}
	// HEAD 未单独注册时回落到 GET（与 net/http.ServeMux 行为一致）
	if r.Method == http.MethodHead {
		if T.serve(T.table(http.MethodGet, false), w, r, userPath) {
			return
		}
	}
	// 2. 再匹配 global 表（未绑定方法的路由）
	if T.serve(&T.global, w, r, userPath) {
		return
	}

	// 处理错误的请求
	if T.HandlerDefault != nil {
		T.HandlerDefault.ServeHTTP(w, r)
		return
	}

	// 默认的错误处理
	w.Header().Set("Connection", "close")
	http.Error(w, fmt.Sprintf("The path does not exist (%s)", userPath), http.StatusNotFound)
}

// segmentPart 结构用于内部解析占位符片段，区分文字部分和占位符名称
type segmentPart struct {
	isPlaceholder bool   // true 表示是占位符 (如 "id"), false 表示是文字 (如 "b")
	value         string // 占位符名称或文字内容
}

// parsePathParamsPreparsed 使用注册时预解析的 segmentPart，避免每次请求重新解析语法
func parsePathParamsPreparsed(userSegments, pathSegments []string, preParsed [][]segmentPart) (result map[string]string, ok bool) {
	if len(userSegments) != len(pathSegments) {
		return nil, false
	}

	result = make(map[string]string, 4) // 预分配小容量，减少扩容
	for i := range userSegments {
		placeholderSegment := pathSegments[i]
		userSegment := userSegments[i]

		// 纯文字段必须精确匹配
		if !strings.Contains(placeholderSegment, "{") && !strings.Contains(placeholderSegment, "}") {
			if placeholderSegment != userSegment {
				return nil, false
			}
			continue
		}

		var params map[string]string
		var okExtract bool
		if preParsed != nil && i < len(preParsed) && preParsed[i] != nil {
			params, okExtract = extractParamsFromSegmentPreparsed(preParsed[i], userSegment)
		} else {
			params, okExtract = extractParamsFromSegment(placeholderSegment, userSegment)
		}
		if !okExtract {
			return nil, false
		}
		maps.Copy(result, params)
	}
	return result, true
}

// extractParamsFromSegment 负责从一个包含占位符的段中提取实际参数值。
// 例如，placeholderSeg="b{id}b", userSeg="b10b"，将提取 "id":"10"。
// 成功返回参数map和true，失败返回nil和false。
func extractParamsFromSegment(placeholderSeg, userSeg string) (map[string]string, bool) {
	parsedParts, ok := parsePlaceholderSegment(placeholderSeg)
	if !ok {
		return nil, false
	}
	return extractParamsFromSegmentPreparsed(parsedParts, userSeg)
}

// extractParamsFromSegmentPreparsed 使用已解析的 parts，仅做字符串匹配与切片
func extractParamsFromSegmentPreparsed(parsedParts []segmentPart, userSeg string) (map[string]string, bool) {
	result := make(map[string]string, len(parsedParts)/2+1)
	userSegIdx := 0
	userSegLen := len(userSeg)

	for i, part := range parsedParts {
		if !part.isPlaceholder {
			partLen := len(part.value)
			if userSegIdx+partLen > userSegLen {
				return nil, false
			}
			if userSeg[userSegIdx:userSegIdx+partLen] != part.value {
				return nil, false
			}
			userSegIdx += partLen
			continue
		}

		var endOfParam int
		if i+1 < len(parsedParts) {
			nextLiteral := parsedParts[i+1].value

			if i+1 == len(parsedParts)-1 {
				// 最后一段文字必须匹配字符串后缀，不能选择第一次出现的位置。
				// "{name}.json" 应能匹配 "a.json.json"。
				if !strings.HasSuffix(userSeg[userSegIdx:], nextLiteral) {
					return nil, false
				}
				endOfParam = userSegLen - len(nextLiteral)
			} else {
				// 保留中间分隔文字的最早匹配语义；
				// 后续占位符仍可吸收剩余内容，无需引入递归回溯。
				foundIdx := strings.Index(
					userSeg[userSegIdx:],
					nextLiteral,
				)
				if foundIdx == -1 {
					return nil, false
				}
				endOfParam = userSegIdx + foundIdx
			}
		} else {
			endOfParam = userSegLen
		}

		if userSegIdx > endOfParam {
			return nil, false
		}
		result[part.value] = userSeg[userSegIdx:endOfParam]
		userSegIdx = endOfParam
	}

	if userSegIdx != userSegLen {
		return nil, false
	}
	return result, true
}

// parsePlaceholderSegment 辅助函数，将占位符段（如 "b{id}b"）解析成
// 包含文字和占位符名称的 segmentPart 序列。
func parsePlaceholderSegment(placeholderSeg string) ([]segmentPart, bool) {
	parts := make([]segmentPart, 0, 4)
	currentBuffer := strings.Builder{}
	inPlaceholder := false

	for i := 0; i < len(placeholderSeg); i++ {
		char := placeholderSeg[i]

		switch char {
		case '{':
			if inPlaceholder {
				return nil, false // 嵌套 { 非法
			}
			if currentBuffer.Len() > 0 {
				parts = append(parts, segmentPart{isPlaceholder: false, value: currentBuffer.String()})
				currentBuffer.Reset()
			}
			inPlaceholder = true
		case '}':
			if !inPlaceholder {
				return nil, false // 多余的 }
			}
			if currentBuffer.Len() == 0 {
				return nil, false // 空占位符 {}
			}
			parts = append(parts, segmentPart{isPlaceholder: true, value: currentBuffer.String()})
			currentBuffer.Reset()
			inPlaceholder = false
		default:
			currentBuffer.WriteByte(char)
		}
	}

	if inPlaceholder {
		return nil, false // 未闭合
	}
	if currentBuffer.Len() > 0 {
		parts = append(parts, segmentPart{isPlaceholder: false, value: currentBuffer.String()})
	}

	// 禁止相邻占位符 {a}{b}
	for i := 0; i < len(parts)-1; i++ {
		if parts[i].isPlaceholder && parts[i+1].isPlaceholder {
			return nil, false
		}
	}
	return parts, true
}
