//go:build windows

package vweb

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// createTestJunction 用系统自带 mklink /J 创建目录联接（junction）。
// 部分受限环境（沙箱、虚拟盘）会拒绝创建重解析点，此时跳过当前测试。
func createTestJunction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o777); err != nil {
		t.Fatalf("mkdir link parent: %v", err)
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("当前环境无法创建 Windows junction，跳过测试: %v (%s)", err, strings.TrimSpace(string(out)))
	}
}

// TestResolvePagePathJunctionRoot 验证站点根目录本身是 junction 时，
// resolvePagePath 返回的是解析后的真实路径（供后续动态解释器作为 GOPATH 使用）。
func TestResolvePagePathJunctionRoot(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "realroot")
	if err := os.MkdirAll(realRoot, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "2.go"), []byte("//mock\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(base, "linkroot")
	createTestJunction(t, linkRoot, realRoot)

	clean, fileAbs, err := resolvePagePath(linkRoot, "", "/2.go", "index.go")
	if err != nil {
		t.Fatalf("resolvePagePath error: %v", err)
	}
	if clean != "2.go" {
		t.Fatalf("cleanPage = %q, want %q", clean, "2.go")
	}
	realAbs, err := filepath.Abs(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(realAbs, "2.go")
	if !strings.EqualFold(fileAbs, want) {
		t.Fatalf("fileAbs = %q, want %q (junction 应被解析为真实路径)", fileAbs, want)
	}
}

// TestResolvePagePathJunctionEscapesRoot 验证根目录内指向根外的 junction 会被拦截。
//
// Go 1.23 起标准库 Lstat 不再把 junction 标记为 ModeSymlink，若内部实现只看
// ModeSymlink，这类 junction 会被当作普通目录放行，从而绕过根目录限制。
func TestResolvePagePathJunctionEscapesRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(root, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.go"), []byte("//mock\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	createTestJunction(t, filepath.Join(root, "escape"), outside)

	_, _, err := resolvePagePath(root, "", "/escape/secret.go", "index.go")
	if !errors.Is(err, errPathEscapesRoot) {
		t.Fatalf("resolvePagePath error = %v, want %v", err, errPathEscapesRoot)
	}
}

// TestServerHandlerDynamicParseTemplateJunctionRoot 验证动态模板解析时传给
// 解释器（SetPath）的根目录是 junction 解析后的真实路径，而不是带 junction 的别名路径。
func TestServerHandlerDynamicParseTemplateJunctionRoot(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "realroot")
	if err := os.MkdirAll(realRoot, 0o777); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(base, "linkroot")
	createTestJunction(t, linkRoot, realRoot)

	const src = "//mock\npackage main\n\nfunc Main() {}\n"
	mock := &mockDynamicTemplater{executeBody: "ok"}
	h := &ServerHandlerDynamic{
		RootPath: linkRoot,
		Module: func(name string) (DynamicTemplater, error) {
			if name != "mock" {
				return nil, errors.New("unexpected module: " + name)
			}
			return mock, nil
		},
	}
	if _, err := h.parseTemplate("2.go", strings.NewReader(src)); err != nil {
		t.Fatalf("parseTemplate error: %v", err)
	}

	realAbs, err := filepath.Abs(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(mock.rootPath, realAbs) {
		t.Fatalf("SetPath root = %q, want %q (应为 junction 的真实路径)", mock.rootPath, realAbs)
	}
}
