//go:build !unix

package vweb

// Follow 模式（非 Unix）：os.Root 在 Windows 上用 O_NOFOLLOW_ANY 原子拒绝
// 一切符号链接（不跟随），与 Follow=true 语义不符，因此回退到
// evalPathWithinRoot（internal/symlink 兼容实现，语义与旧实现一致）。
// 注：stdlib filepath.EvalSymlinks 在 Windows 上解析软连接不可靠（实测失败）。

import (
	"os"
)

func newFollowRoot(rootPath string) (*followStaticRoot, error) {
	return &followStaticRoot{rootPath: rootPath}, nil
}

func (T *followStaticRoot) stat(rel string) (os.FileInfo, error) {
	realPath, err := resolveFollowPath(T.rootPath, rel)
	if err != nil {
		return nil, err
	}
	return os.Stat(realPath)
}

func (T *followStaticRoot) open(rel string) (*os.File, error) {
	realPath, err := resolveFollowPath(T.rootPath, rel)
	if err != nil {
		return nil, err
	}
	return os.Open(realPath)
}
