package vweb

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestRoute_ServeHTTP(t *testing.T) {
	t.Run("exact path", func(t *testing.T) {
		var r Route
		r.Func("/test", func(w http.ResponseWriter, req *http.Request) {
			w.Write([]byte("test response"))
		})
		req := httptest.NewRequest("GET", "http://example.com/test", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != "test response" {
			t.Fatalf("expected status 200 and body 'test response', got %d / %q", w.Code, w.Body.String())
		}
	})

	t.Run("regex path", func(t *testing.T) {
		var r Route
		r.Func("^/user/[0-9]+$", func(w http.ResponseWriter, req *http.Request) {
			w.Write([]byte("user"))
		})
		req := httptest.NewRequest("GET", "http://example.com/user/123", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != "user" {
			t.Fatalf("expected regex route to match and return 'user', got %d / %q", w.Code, w.Body.String())
		}
	})

	t.Run("wildcard path", func(t *testing.T) {
		var r Route
		r.Func("/wild/*", func(w http.ResponseWriter, req *http.Request) {
			w.Write([]byte("wildcard"))
		})
		req := httptest.NewRequest("GET", "http://example.com/wild/foo", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != "wildcard" {
			t.Fatalf("expected wildcard route to match and return 'wildcard', got %d / %q", w.Code, w.Body.String())
		}
	})

	t.Run("custom handler error", func(t *testing.T) {
		var r Route
		r.HandlerDefault = func(w http.ResponseWriter, req *http.Request) {
			w.WriteHeader(http.StatusTeapot)
			w.Write([]byte("custom error"))
		}
		req := httptest.NewRequest("GET", "http://example.com/nothing", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusTeapot || w.Body.String() != "custom error" {
			t.Fatalf("expected custom handler error to run, got %d / %q", w.Code, w.Body.String())
		}
	})

	t.Run("site manager sets request context", func(t *testing.T) {
		var r Route
		sm := new(SiteMan)
		site := new(Site)
		sm.Add("example.com", site)
		r.SetSiteMan(sm)
		r.Dot("/dot", func(d Doter) {
			d.Response().Write([]byte("ok"))
		})
		req := httptest.NewRequest("GET", "http://example.com/dot", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.String() != "ok" {
			t.Fatalf("expected dot route to respond 'ok', got %d / %q", w.Code, w.Body.String())
		}
	})

	t.Run("missing site host returns 500", func(t *testing.T) {
		var r Route
		sm := new(SiteMan)
		r.SetSiteMan(sm)
		req := httptest.NewRequest("GET", "http://example.com/test", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500 when host is not found, got %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "Not supported Hijacker") {
			t.Fatalf("expected hijack unsupported error body, got %q", w.Body.String())
		}
	})

	t.Run("Path placeholder test", func(t *testing.T) {
		var r Route
		r.Func("/test/{a}/b", func(w http.ResponseWriter, r *http.Request) {
			if params, ok := r.Context().Value(URLParamsContextKey).(map[string]string); ok {
				w.Write(fmt.Appendf(nil, "a: %v", params["a"]))
			}
		})
		req := httptest.NewRequest("GET", "http://example.com/test/123456/b", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Body.String() != "a: 123456" {
			t.Fatalf("expected path placeholder to work, got %q", w.Body.String())
		}
	})
}

func TestRoute_NilHandlerRemoves(t *testing.T) {
	var r Route
	called := 0
	r.Func("/x", func(w http.ResponseWriter, req *http.Request) { called++ })
	r.Func("/x", nil)
	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/x", nil))
	if called != 0 {
		t.Fatal("删除后 handler 不应被调用")
	}
	if rw.Code != http.StatusNotFound {
		t.Fatalf("期望 404，得到 %d", rw.Code)
	}
}

func TestRoute_DefaultErrorHandler(t *testing.T) {
	var r Route
	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/none", nil))
	if rw.Code != http.StatusNotFound {
		t.Fatalf("期望 404，得到 %d", rw.Code)
	}
	if rw.Header().Get("Connection") != "close" {
		t.Fatal("默认错误应设置 Connection: close")
	}
}

func TestRoute_ExactBeatsPattern(t *testing.T) {
	var r Route
	var hits []string
	r.Func("^/x$", func(w http.ResponseWriter, req *http.Request) { hits = append(hits, "regex") })
	r.Func("/x", func(w http.ResponseWriter, req *http.Request) { hits = append(hits, "exact") })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if len(hits) == 0 || hits[0] != "exact" {
		t.Fatalf("精确匹配应优先，实际=%v", hits)
	}
}

func TestRoute_PlaceholderOverwrite(t *testing.T) {
	var r Route
	r.Func("/a/{x}/b/{x}/c", func(w http.ResponseWriter, req *http.Request) {
		params := req.Context().Value(URLParamsContextKey).(map[string]string)
		w.Write([]byte(params["x"]))
	})
	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/a/1/b/2/c", nil))
	if rw.Body.String() != "2" {
		t.Fatalf("重叠占位符应后者覆盖，得到 %q", rw.Body.String())
	}
}

func TestRoute_InvalidPlaceholderPanics(t *testing.T) {
	cases := []string{"/a/{}/b", "/a/{a}{b}/c", "/a/{a/b", "/a/a}/b"}
	for _, p := range cases {
		func(p string) {
			defer func() {
				if recover() == nil {
					t.Errorf("非法占位符 %q 应 panic", p)
				}
			}()
			var r Route
			r.Func(p, func(w http.ResponseWriter, req *http.Request) {})
		}(p)
	}
}

func TestRoute_DirMismatch(t *testing.T) {
	var r Route
	r.Func("/a/", func(w http.ResponseWriter, req *http.Request) { w.Write([]byte("dir")) })
	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/a", nil))
	if rw.Code != http.StatusNotFound {
		t.Fatalf("目录路由不应匹配无尾斜杠路径，得到 %d", rw.Code)
	}
}

func TestRoute_ContextContainsRouter(t *testing.T) {
	var r Route
	r.Func("/x", func(w http.ResponseWriter, req *http.Request) {
		if req.Context().Value(RouterContextKey) == nil {
			t.Fatal("上下文应包含 RouterContextKey")
		}
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
}

func TestRoute_WildcardDoesNotCrossSlash(t *testing.T) {
	var r Route
	r.Func("/wild/*", func(w http.ResponseWriter, req *http.Request) { w.Write([]byte("w")) })

	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/wild/foo", nil))
	if rw.Body.String() != "w" {
		t.Fatalf("单段通配应匹配，得到 %q", rw.Body.String())
	}

	rw2 := httptest.NewRecorder()
	r.ServeHTTP(rw2, httptest.NewRequest("GET", "/wild/foo/bar", nil))
	if rw2.Body.String() == "w" {
		t.Fatalf("path.Match 的 * 不跨 /，多段路径不应匹配。若期望跨段请调整实现")
	}
}

func TestRoute_SetSiteMan_Nil(t *testing.T) {
	var r Route
	r.SetSiteMan(nil)
	r.Func("/x", func(w http.ResponseWriter, req *http.Request) {})
	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/x", nil))
	if rw.Code != http.StatusOK {
		t.Fatalf("期望 200，得到 %d", rw.Code)
	}
}

// TestRoute_Boundary 覆盖精确/正则优先、重叠占位符、非法占位符、目录严格匹配。
func TestRoute_Boundary(t *testing.T) {
	t.Run("精确优先于正则", func(t *testing.T) {
		var r Route
		var hit []string
		r.Func("^/x$", func(http.ResponseWriter, *http.Request) { hit = append(hit, "regex") })
		r.Func("/x", func(http.ResponseWriter, *http.Request) { hit = append(hit, "exact") })
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
		if len(hit) == 0 || hit[0] != "exact" {
			t.Fatalf("精确应优先，实际=%v", hit)
		}
	})

	t.Run("通配 * 不跨 /", func(t *testing.T) {
		var r Route
		r.Func("/wild/*", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("w")) })
		rw := httptest.NewRecorder()
		r.ServeHTTP(rw, httptest.NewRequest("GET", "/wild/foo/bar", nil))
		if rw.Body.String() == "w" {
			t.Fatal("path.Match 的 * 不应跨 /")
		}
	})
}

// TestRoute_Interfaces 保证 Route 与 Method 视图都满足路由接口。
func TestRoute_Interfaces(t *testing.T) {
	var _ Router = (*Route)(nil)
	var _ HandleRouter = (*methodRouter)(nil)

	var r Route
	if r.Method(http.MethodGet) == nil {
		t.Fatal("Method 不应返回 nil")
	}
}

// TestRoute_MethodIsolation 同一路径不同方法互不覆盖。
func TestRoute_MethodIsolation(t *testing.T) {
	var r Route
	var hits []string
	r.Method("GET").Func("/x", func(http.ResponseWriter, *http.Request) { hits = append(hits, "GET") })
	r.Method("POST").Func("/x", func(http.ResponseWriter, *http.Request) { hits = append(hits, "POST") })

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/x", nil))

	if !reflect.DeepEqual(hits, []string{"GET", "POST"}) {
		t.Fatalf("期望 GET/POST 各自命中，实际=%v", hits)
	}
}

// TestRoute_MethodBeatsGlobal 方法表优先于 global 表。
func TestRoute_MethodBeatsGlobal(t *testing.T) {
	var r Route
	got := ""
	r.Func("/x", func(http.ResponseWriter, *http.Request) { got = "global" })
	r.Method("GET").Func("/x", func(http.ResponseWriter, *http.Request) { got = "GET" })

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if got != "GET" {
		t.Fatalf("GET 应命中方法表，实际=%q", got)
	}

	got = ""
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/x", nil))
	if got != "global" {
		t.Fatalf("POST 应回落到 global 表，实际=%q", got)
	}
}

// TestRoute_MethodMissFallsBackToGlobal 方法未命中时回落 global；都没有则走默认错误处理。
func TestRoute_MethodMissFallsBackToGlobal(t *testing.T) {
	var r Route
	r.Method("GET").Func("/x", func(http.ResponseWriter, *http.Request) {})

	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("POST", "/x", nil))
	if rw.Code != http.StatusNotFound {
		t.Fatalf("POST 无注册且无 global 时应 404，得到 %d", rw.Code)
	}

	r.HandlerDefault = func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}
	rw = httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("POST", "/x", nil))
	if rw.Code != http.StatusTeapot {
		t.Fatalf("方法未命中应交给 HandlerDefault，得到 %d", rw.Code)
	}

	r.Func("/x", func(w http.ResponseWriter, req *http.Request) { w.Write([]byte("global")) })
	rw = httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("POST", "/x", nil))
	if rw.Body.String() != "global" {
		t.Fatalf("方法未命中应回落 global，得到 %q", rw.Body.String())
	}
}

// TestRoute_MethodTableFirst 锁死语义：整张方法表优先于 global 表（含 global 精确匹配）。
func TestRoute_MethodTableFirst(t *testing.T) {
	var r Route
	got := ""
	r.Func("/api/x", func(http.ResponseWriter, *http.Request) { got = "global-exact" })
	r.Method("GET").Func("^/api/", func(http.ResponseWriter, *http.Request) { got = "get-pattern" })

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/x", nil))
	if got != "get-pattern" {
		t.Fatalf("方法表优先于 global 精确，实际=%q", got)
	}

	got = ""
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/x", nil))
	if got != "global-exact" {
		t.Fatalf("方法未命中应回落 global 精确，实际=%q", got)
	}
}

// TestRoute_MethodNormalize 方法名忽略大小写与空白，""/"*" 等价 global。
func TestRoute_MethodNormalize(t *testing.T) {
	var r Route
	called := 0
	r.Method(" get ").Func("/x", func(http.ResponseWriter, *http.Request) { called++ })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if called != 1 {
		t.Fatalf(`Method(" get ") 应归一为 GET，实际调用 %d 次`, called)
	}

	var r2 Route
	var hits []string
	r2.Method("").Func("/a", func(http.ResponseWriter, *http.Request) { hits = append(hits, "a") })
	r2.Method("*").Func("/b", func(http.ResponseWriter, *http.Request) { hits = append(hits, "b") })
	r2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/a", nil))
	r2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("DELETE", "/b", nil))
	if !reflect.DeepEqual(hits, []string{"a", "b"}) {
		t.Fatalf(`Method("")/Method("*") 应等价 global，实际=%v`, hits)
	}
}

// TestRoute_MethodDeleteIsScoped 删除只影响本方法表，不波及其它方法与 global。
func TestRoute_MethodDeleteIsScoped(t *testing.T) {
	var r Route
	got := ""
	r.Method("GET").Func("/x", func(http.ResponseWriter, *http.Request) { got = "GET" })
	r.Method("POST").Func("/x", func(http.ResponseWriter, *http.Request) { got = "POST" })
	r.Func("/y", func(http.ResponseWriter, *http.Request) { got = "global" })

	r.Method("GET").Func("/x", nil)

	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/x", nil))
	if rw.Code != http.StatusNotFound || got != "" {
		t.Fatalf("GET 应已删除，得到 %d / %q", rw.Code, got)
	}

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/x", nil))
	if got != "POST" {
		t.Fatalf("POST 不应被删除，实际=%q", got)
	}

	got = ""
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/y", nil))
	if got != "global" {
		t.Fatalf("global 不应被删除，实际=%q", got)
	}
}

// TestRoute_MethodHandle 方法视图支持直接注册 http.Handler，并在 nil 时删除。
func TestRoute_MethodHandle(t *testing.T) {
	var r Route
	r.Method("PUT").Handle("/h", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Write([]byte("put"))
	}))

	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("PUT", "/h", nil))
	if rw.Body.String() != "put" {
		t.Fatalf("PUT 应命中 Handle 注册，得到 %q", rw.Body.String())
	}

	rw = httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/h", nil))
	if rw.Code != http.StatusNotFound {
		t.Fatalf("GET 不应命中 PUT 注册，得到 %d", rw.Code)
	}

	r.Method("PUT").Handle("/h", nil)
	rw = httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("PUT", "/h", nil))
	if rw.Code != http.StatusNotFound {
		t.Fatalf("Handle(nil) 应删除注册，得到 %d", rw.Code)
	}
}

// TestRoute_MethodDotPlaceholder 方法视图下的占位符路由仍写入路径参数。
func TestRoute_MethodDotPlaceholder(t *testing.T) {
	var r Route
	r.Method("GET").Dot("/user/{id}", func(d Doter) {
		params, _ := d.Context().Value(URLParamsContextKey).(map[string]string)
		d.Response().WriteString("id=" + params["id"])
	})

	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("GET", "/user/42", nil))
	if rw.Body.String() != "id=42" {
		t.Fatalf("期望 id=42，得到 %q", rw.Body.String())
	}

	rw = httptest.NewRecorder()
	r.ServeHTTP(rw, httptest.NewRequest("POST", "/user/42", nil))
	if rw.Code != http.StatusNotFound {
		t.Fatalf("POST 不应命中 GET 注册，得到 %d", rw.Code)
	}
}

// TestRoute_HeadFallsBackToGet HEAD 未单独注册时回落 GET；单独注册时优先。
func TestRoute_HeadFallsBackToGet(t *testing.T) {
	var r Route
	called := 0
	r.Method("GET").Func("/h", func(http.ResponseWriter, *http.Request) { called++ })

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/h", nil))
	if called != 1 {
		t.Fatalf("HEAD 应回落 GET，实际调用 %d 次", called)
	}

	var r2 Route
	got := ""
	r2.Method("GET").Func("/h", func(http.ResponseWriter, *http.Request) { got = "GET" })
	r2.Method("HEAD").Func("/h", func(http.ResponseWriter, *http.Request) { got = "HEAD" })
	r2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodHead, "/h", nil))
	if got != "HEAD" {
		t.Fatalf("单独注册的 HEAD 应优先，实际=%q", got)
	}
}

// TestRoute_MethodConcurrentRegister 并发注册不同方法后所有路由都应存在。
func TestRoute_MethodConcurrentRegister(t *testing.T) {
	var r Route
	methods := []string{http.MethodGet, http.MethodPost, http.MethodPut}
	const n = 9

	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			method := methods[i%len(methods)]
			url := fmt.Sprintf("/c/%d", i)
			for j := 0; j < 100; j++ {
				r.Method(method).Func(url, func(http.ResponseWriter, *http.Request) {})
				r.Method(method).Handle(url, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			}
		}(i)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/c/0", nil))
		}
	}()

	wg.Wait()
	<-done

	for i := 0; i < n; i++ {
		method := methods[i%len(methods)]
		rw := httptest.NewRecorder()
		r.ServeHTTP(rw, httptest.NewRequest(method, fmt.Sprintf("/c/%d", i), nil))
		if rw.Code != http.StatusOK {
			t.Fatalf("%s /c/%d 应命中，得到 %d", method, i, rw.Code)
		}
	}
}
