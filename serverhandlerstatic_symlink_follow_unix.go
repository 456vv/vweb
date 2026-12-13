//go:build unix

package vweb

// Follow 模式（Unix）：os.Root（openat2 RESOLVE_BENEATH）内核级受限，
// 跟随符号链接但保证不越出根目录（越界 → EXDEV）。

import (
	"os"
	"path/filepath"
)

func newFollowRoot(rootPath string) (*followStaticRoot, error) {
	r, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	return &followStaticRoot{rootPath: rootPath, root: r}, nil
}

func (T *followStaticRoot) stat(rel string) (os.FileInfo, error) {
	return T.root.Stat(filepath.FromSlash(rel))
}

func (T *followStaticRoot) open(rel string) (*os.File, error) {
	return T.root.Open(filepath.FromSlash(rel))
}
