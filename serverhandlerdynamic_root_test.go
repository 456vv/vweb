package vweb

import (
	"io"
	"net/url"
	"strings"
	"testing"
	"time"
)

// 虚拟存储（ReadFile != nil）时 RootPath 是逻辑前缀，parseTemplate 传给解释器的
// 根目录必须保持原样，不能被改写成绝对路径/真实路径。
func TestServerHandlerDynamic_ParseTemplate_VirtualRootUnchanged(t *testing.T) {
	mock := &mockDynamicTemplater{}
	h := &ServerHandlerDynamic{
		RootPath: "/virtual",
		ReadFile: func(string, *url.URL) (io.ReadCloser, time.Time, error) {
			return io.NopCloser(strings.NewReader("")), time.Time{}, nil
		},
		Module: func(string) (DynamicTemplater, error) {
			return mock, nil
		},
	}
	if _, err := h.parseTemplate("index.html", strings.NewReader("//mock\n")); err != nil {
		t.Fatalf("parseTemplate error: %v", err)
	}
	if mock.rootPath != "/virtual" {
		t.Fatalf("SetPath root = %q, want %q", mock.rootPath, "/virtual")
	}
	if mock.pagePath != "index.html" {
		t.Fatalf("SetPath page = %q, want %q", mock.pagePath, "index.html")
	}
}
