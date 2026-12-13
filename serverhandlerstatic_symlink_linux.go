//go:build linux

package vweb

// 拒绝符号链接的受限根（Linux）：openat2 一次解析整条路径。
// 任何组件是符号链接 → ELOOP → 403；".." 越界 → EXDEV → 403；
// 相比逐组件 Lstat，把 O(路径深度) 的检测降为 O(1) syscall。
// 内核不支持 openat2（<5.6）时回退到 os.Root 逐组件 Lstat。

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

type rejectStaticRoot struct {
	path     string   // 根目录词法路径（回退模式使用）
	dir      *os.File // 根目录 fd（openat2 的 dirfd）
	fallback *os.Root // openat2 不可用时的回退受限根
}

func openRejectRoot(rootPath string) (staticRoot, error) {
	dir, err := os.Open(rootPath)
	if err != nil {
		return nil, err
	}
	return &rejectStaticRoot{path: rootPath, dir: dir}, nil
}

func (T *rejectStaticRoot) Close() error {
	err := T.dir.Close()
	if T.fallback != nil {
		if ferr := T.fallback.Close(); err == nil {
			err = ferr
		}
	}
	return err
}

// stat 阶段 A：O_PATH|O_NOFOLLOW 打开（永不阻塞，FIFO 也安全）+ fstat。
func (T *rejectStaticRoot) stat(rel string) (os.FileInfo, error) {
	fd, err := unix.Openat2(int(T.dir.Fd()), filepath.FromSlash(rel), &unix.OpenHow{
		Flags:   unix.O_PATH | unix.O_CLOEXEC | unix.O_NOFOLLOW,
		Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_SYMLINKS,
	})
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
		return T.statFallback(rel)
	}
	if err != nil {
		return nil, &os.PathError{Op: "stat", Path: rel, Err: err}
	}
	f := os.NewFile(uintptr(fd), rel)
	fi, ferr := f.Stat()
	f.Close()
	if ferr != nil {
		return nil, ferr
	}
	return fi, nil
}

// open 阶段 B：O_RDONLY 打开（内核原子保证无符号链接、不越界）。
func (T *rejectStaticRoot) open(rel string) (*os.File, error) {
	fd, err := unix.Openat2(int(T.dir.Fd()), filepath.FromSlash(rel), &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_IN_ROOT | unix.RESOLVE_NO_SYMLINKS,
	})
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
		return T.openFallback(rel)
	}
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: rel, Err: err}
	}
	return os.NewFile(uintptr(fd), rel), nil
}

// statFallback/openFallback：openat2 不可用的内核（<5.6），
// 用 os.Root 逐组件 Lstat 检测符号链接，语义与 Linux 主路径一致。
func (T *rejectStaticRoot) statFallback(rel string) (os.FileInfo, error) {
	if T.fallback == nil {
		r, err := os.OpenRoot(T.path)
		if err != nil {
			return nil, err
		}
		T.fallback = r
	}
	return lstatReject(T.fallback, rel)
}

func (T *rejectStaticRoot) openFallback(rel string) (*os.File, error) {
	if T.fallback == nil {
		r, err := os.OpenRoot(T.path)
		if err != nil {
			return nil, err
		}
		T.fallback = r
	}
	return T.fallback.Open(filepath.FromSlash(rel))
}

func isSymlinkReject(err error) bool {
	return errors.Is(err, errSymlinkRejected) ||
		errors.Is(err, errSymlinkFailure) ||
		errors.Is(err, errPathEscapesRoot) ||
		errors.Is(err, syscall.ELOOP) ||
		errors.Is(err, syscall.EMLINK) ||
		errors.Is(err, syscall.EXDEV)
}

func isFdExhausted(err error) bool {
	return errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE)
}
