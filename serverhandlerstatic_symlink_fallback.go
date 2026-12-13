//go:build !linux

package vweb

// 拒绝符号链接的受限根（非 Linux）：os.Root 原生拒绝。
// Windows 上 os.Root 内部用 O_NOFOLLOW_ANY 原子拒绝路径中任何符号链接，
// 阶段 A 用 Lstat 校验最终组件（不跟随），阶段 B 的 Open 兜底中间组件。

import (
	"errors"
	"os"
	"path/filepath"
)

type rejectStaticRoot struct {
	root *os.Root
}

func openRejectRoot(rootPath string) (staticRoot, error) {
	r, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	return &rejectStaticRoot{root: r}, nil
}

func (T *rejectStaticRoot) Close() error {
	return T.root.Close()
}

func (T *rejectStaticRoot) stat(rel string) (os.FileInfo, error) {
	fi, err := T.root.Lstat(filepath.FromSlash(rel))
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, errSymlinkRejected
	}
	return fi, nil
}

func (T *rejectStaticRoot) open(rel string) (*os.File, error) {
	return T.root.Open(filepath.FromSlash(rel))
}

func isSymlinkReject(err error) bool {
	return errors.Is(err, errSymlinkRejected) ||
		errors.Is(err, errSymlinkFailure) ||
		errors.Is(err, errPathEscapesRoot)
}

func isFdExhausted(err error) bool {
	return false
}
