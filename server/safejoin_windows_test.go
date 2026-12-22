//go:build windows

package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// createJunctionForTest 用系统自带 mklink /J 创建目录联接（junction）。
// 部分受限环境（沙箱、虚拟盘）会拒绝创建重解析点，此时跳过当前测试。
func createJunctionForTest(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o777); err != nil {
		t.Fatalf("mkdir link parent: %v", err)
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("当前环境无法创建 Windows junction，跳过测试: %v (%s)", err, strings.TrimSpace(string(out)))
	}
}

// TestSafeJoinRootJunctionRoot 验证站点根目录是 junction 时，错误页仍能解析到
// 真实路径（标准库 filepath.EvalSymlinks 在 Go 1.23+ 的 Windows 上会在此失败）。
func TestSafeJoinRootJunctionRoot(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "realroot")
	errDir := filepath.Join(realRoot, "errors")
	if err := os.MkdirAll(errDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(errDir, "404.html"), []byte("not found"), 0o666); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(base, "linkroot")
	createJunctionForTest(t, linkRoot, realRoot)

	got, err := safeJoinRoot(linkRoot, "errors/404.html")
	if err != nil {
		t.Fatalf("safeJoinRoot error: %v", err)
	}
	realAbs, err := filepath.Abs(realRoot)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(realAbs, "errors", "404.html")
	if !strings.EqualFold(got, want) {
		t.Fatalf("safeJoinRoot = %q, want %q", got, want)
	}
}

// TestSafeJoinRootRejectsJunctionEscape 验证根目录内指向根外的 junction 会被拦截。
func TestSafeJoinRootRejectsJunctionEscape(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(root, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.html"), []byte("secret"), 0o666); err != nil {
		t.Fatal(err)
	}
	createJunctionForTest(t, filepath.Join(root, "escape"), outside)

	if _, err := safeJoinRoot(root, "escape/secret.html"); err == nil {
		t.Fatal("expected error for junction escaping root, got nil")
	}
}
