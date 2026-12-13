package vweb

// VW-08：静态文件符号链接策略测试。
//   - FollowSymlinks=true：跟随符号链接但限制在根内（os.Root），越界 → 403；
//   - FollowSymlinks=false（零值默认）：拒绝符号链接，根内/根外链接一律 403。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/456vv/vweb/v3/internal/symlink"
)

func symlinkOrSkip(t *testing.T, oldname, newname string) {
	t.Helper()
	if err := os.Symlink(oldname, newname); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
}

// requireSymlinkResolve 探测当前环境能否解析软连接。
// Follow 模式在非 Unix 平台依赖 internal/symlink 兼容实现；
// 个别受限环境（如 ACL 受限的临时目录）下该实现无法解析时跳过，
// 避免把环境问题误判为实现回归。
func requireSymlinkResolve(t *testing.T, p string) {
	t.Helper()
	if _, err := symlink.EvalSymlinks(p); err != nil {
		t.Skipf("symlink resolution unsupported in this environment: %v", err)
	}
}

// Follow=true：根内文件符号链接被跟随并提供。
func TestStaticFollowSymlinkInsideRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "a.txt"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(root, "real", "a.txt"), filepath.Join(root, "link.txt"))
	requireSymlinkResolve(t, filepath.Join(root, "link.txt"))

	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: true}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/link.txt", nil))

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != "inside" {
		t.Fatalf("body = %q, want %q", rr.Body.String(), "inside")
	}
}

// Follow=true：根内符号链接目录被跟随并提供。
func TestStaticFollowSymlinkDirInsideRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "a.txt"), []byte("dir-inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(root, "real"), filepath.Join(root, "sub"))
	requireSymlinkResolve(t, filepath.Join(root, "sub"))

	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: true}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/sub/a.txt", nil))

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if rr.Body.String() != "dir-inside" {
		t.Fatalf("body = %q", rr.Body.String())
	}
}

// Follow=true：指向根外的文件符号链接 → 403，不泄漏内容。
func TestStaticFollowSymlinkEscapeForbidden(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, secret, filepath.Join(root, "link.txt"))
	requireSymlinkResolve(t, filepath.Join(root, "link.txt"))

	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: true}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/link.txt", nil))

	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "secret-content") {
		t.Fatalf("secret content leaked: %s", rr.Body.String())
	}
}

// Follow=true：指向根外的目录符号链接 → 403，不泄漏内容。
func TestStaticFollowSymlinkDirEscapeForbidden(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, filepath.Join(root, "out"))
	requireSymlinkResolve(t, filepath.Join(root, "out"))

	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: true}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/out/secret.txt", nil))

	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "secret-content") {
		t.Fatalf("secret content leaked: %s", rr.Body.String())
	}
}

// Follow=false（零值默认）：根内符号链接也拒绝 → 403。
func TestStaticRejectSymlinkInsideRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "a.txt"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(root, "real", "a.txt"), filepath.Join(root, "link.txt"))

	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: false}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/link.txt", nil))

	if rr.Code != http.StatusForbidden {
		t.Fatalf("FollowSymlinks=false: status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "inside") {
		t.Fatalf("content leaked: %s", rr.Body.String())
	}
}

// Follow=false：符号链接目录中间组件也被拒绝 → 403。
func TestStaticRejectSymlinkDirComponent(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "real", "a.txt"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, filepath.Join(root, "real"), filepath.Join(root, "sub"))

	h := &ServerHandlerStatic{RootPath: root} // 零值 = 拒绝
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/sub/a.txt", nil))

	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "inside") {
		t.Fatalf("content leaked: %s", rr.Body.String())
	}
}

// Follow=false：越界符号链接 → 403（nginx disable_symlinks on 语义）。
func TestStaticRejectSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, secret, filepath.Join(root, "link.txt"))

	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: false}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/link.txt", nil))

	if rr.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "secret-content") {
		t.Fatalf("secret content leaked: %s", rr.Body.String())
	}
}

// 两种模式对普通文件的行为一致：200 全量。
func TestStaticFollowSymlinkModesServePlainFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}

	// reject 模式（os.Root，不依赖符号链接解析）
	h := &ServerHandlerStatic{RootPath: root, FollowSymlinks: false}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/a.txt", nil))
	if rr.Code != http.StatusOK || rr.Body.String() != "plain" {
		t.Fatalf("FollowSymlinks=false: status = %d, body = %s", rr.Code, rr.Body.String())
	}

	// follow 模式（依赖 internal/symlink 解析）
	requireSymlinkResolve(t, filepath.Join(root, "a.txt"))
	h = &ServerHandlerStatic{RootPath: root, FollowSymlinks: true}
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/a.txt", nil))
	if rr.Code != http.StatusOK || rr.Body.String() != "plain" {
		t.Fatalf("FollowSymlinks=true: status = %d, body = %s", rr.Code, rr.Body.String())
	}
}
