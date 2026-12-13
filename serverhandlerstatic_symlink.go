package vweb

// 受限静态根（VW-08）：把路径解析 + 符号链接策略下沉到内核/受限句柄，
// 消除逐组件 EvalSymlinks 的 O(深度) syscall 放大。
//
//   - followStaticRoot：FollowSymlinks=true。
//     Unix：os.Root（openat2 RESOLVE_BENEATH），跟随符号链接但内核保证不越出根目录；
//     !unix：os.Root 不跟随符号链接（Windows O_NOFOLLOW_ANY），
//     回退到 evalPathWithinRoot（internal/symlink 兼容实现，语义与旧实现一致）。
//   - rejectStaticRoot：FollowSymlinks=false（默认），拒绝符号链接。
//     Linux：openat2 RESOLVE_NO_SYMLINKS 一次解析整条路径；
//     其他平台：os.Root 原生拒绝（Windows O_NOFOLLOW_ANY）+ Lstat 校验最终组件。

import (
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// cleanPagePath 词法规范化页面路径（纯字符串，0 次 syscall）。
// 与 resolvePagePath 的规范化部分一致，但不做符号链接解析：
// 路径安全由受限根（os.Root / openat2 / EvalSymlinks 校验）在访问时保证。
// 支持 /a/../b：path.Clean("/"+pagePath) 消解 ".."，前导 "/" 保证不能越出根。
func cleanPagePath(pagePath, urlPath, defaultPage string) (string, error) {
	if pagePath == "" {
		pagePath = urlPath
	}
	pagePath = path.Clean("/" + pagePath)
	pagePath = strings.TrimPrefix(pagePath, "/")
	if pagePath == "" || pagePath == "." {
		pagePath = defaultPage
	}
	if !isLocalPath(pagePath) {
		return "", errPathTraversal
	}
	return pagePath, nil
}

// staticRoot 受限根目录句柄：所有操作都不会逃出根目录。
type staticRoot interface {
	stat(rel string) (os.FileInfo, error) // 阶段 A：受限元数据（含符号链接策略）
	open(rel string) (*os.File, error)    // 阶段 B：受限打开
	Close() error
}

// openStaticRoot 打开受限根目录（1 次 syscall）。
func openStaticRoot(rootPath string, follow bool) (staticRoot, error) {
	if follow {
		return newFollowRoot(rootPath)
	}
	return openRejectRoot(rootPath)
}

// followStaticRoot 跟随符号链接但限制在根内。
type followStaticRoot struct {
	rootPath string
	root     *os.Root // unix: 内核受限根；!unix: nil（词法解析回退）
}

func (T *followStaticRoot) Close() error {
	if T.root != nil {
		return T.root.Close()
	}
	return nil
}

// resolveFollowPath 解析符号链接并把真实路径限制在根内（!unix 回退路径）。
// 复用 evalPathWithinRoot：其内部使用 internal/symlink 兼容实现。
// 说明：stdlib filepath.EvalSymlinks 在 Windows 上解析软连接不可靠（实测失败），
// 故沿用 internal/symlink（旧版 stdlib 移植 + 长路径支持）。
func resolveFollowPath(rootPath, rel string) (string, error) {
	rootAbs, err := filepath.Abs(rootPath)
	if err != nil {
		return "", errInvalidRootPath
	}
	targetAbs := filepath.Join(rootAbs, filepath.FromSlash(rel))
	return evalPathWithinRoot(rootAbs, targetAbs)
}

// staticStatus 把受限 Stat/Open 错误映射为 HTTP 状态与响应体。
//
// 错误分类：
//   - 不存在（ENOENT/ENOTDIR）→ 404；
//   - 无权限 → 403；
//   - 符号链接被拒（reject 模式）/ 越界（follow 模式）→ 403；
//   - 其他未知错误：词法路径实际存在但受限访问失败，判为符号链接越界（403），
//     否则 500。该兜底只发生在错误路径上，不增加成功路径成本。
func staticStatus(rootPath, rel string, err error) (int, string) {
	switch {
	case os.IsNotExist(err):
		return http.StatusNotFound, "File not found"
	case os.IsPermission(err):
		return http.StatusForbidden, "Forbidden"
	case errors.Is(err, errInvalidRootPath):
		return http.StatusInternalServerError, err.Error()
	case isSymlinkReject(err):
		return http.StatusForbidden, "Forbidden"
	case isFdExhausted(err):
		return http.StatusInternalServerError, err.Error()
	default:
		// 词法路径存在但受限访问失败 → 符号链接越界（TOCTOU 兜底）
		if _, lerr := os.Lstat(filepath.Join(rootPath, filepath.FromSlash(rel))); lerr == nil {
			return http.StatusForbidden, "Forbidden"
		}
		return http.StatusInternalServerError, err.Error()
	}
}
