//go:build windows

package symlink

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// createJunction 在 link 处创建指向 target 的 Windows 目录联接（junction，挂载点重解析点）。
//
// 部分受限环境（沙箱、虚拟盘）会拒绝创建重解析点并返回 ERROR_ACCESS_DENIED，
// 调用方（测试）据此跳过依赖 junction 的用例。
func createJunction(link, target string) error {
	if err := os.Mkdir(link, 0o777); err != nil {
		return err
	}

	// REPARSE_DATA_BUFFER（MountPointReparseBuffer 布局，全部小端）：
	//   0  ReparseTag        uint32
	//   4  ReparseDataLength uint16
	//   6  Reserved          uint16
	//   8  SubstituteNameOffset uint16
	//  10  SubstituteNameLength uint16
	//  12  PrintNameOffset      uint16
	//  14  PrintNameLength      uint16
	//  16  PathBuffer（UTF-16，末尾含 NUL 终止符；两个长度字段都不含 NUL）
	sub := utf16.Encode([]rune(`\??\` + target))
	prn := utf16.Encode([]rune(target))
	pathBuf := make([]uint16, 0, len(sub)+1+len(prn)+1)
	subOff := 0
	pathBuf = append(pathBuf, sub...)
	subLen := len(sub) * 2
	pathBuf = append(pathBuf, 0)
	prnOff := len(pathBuf) * 2
	pathBuf = append(pathBuf, prn...)
	prnLen := len(prn) * 2
	pathBuf = append(pathBuf, 0)

	buf := make([]byte, 16+len(pathBuf)*2)
	binary.LittleEndian.PutUint32(buf[0:4], windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(8+len(pathBuf)*2))
	binary.LittleEndian.PutUint16(buf[8:10], uint16(subOff))
	binary.LittleEndian.PutUint16(buf[10:12], uint16(subLen))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(prnOff))
	binary.LittleEndian.PutUint16(buf[14:16], uint16(prnLen))
	for i, v := range pathBuf {
		binary.LittleEndian.PutUint16(buf[16+i*2:], v)
	}

	linkp, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(linkp, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)

	var ret uint32
	return windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &buf[0], uint32(len(buf)), nil, 0, &ret, nil)
}

// mustJunction 创建一个指向 target 的 junction，环境不允许创建时跳过当前测试。
func mustJunction(t *testing.T, target string) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "junction")
	if err := createJunction(link, target); err != nil {
		t.Skipf("当前环境不允许创建 Windows junction，跳过测试: %v", err)
	}
	return link
}

// TestEvalSymlinksJunction 验证 junction 会被解析成真实路径。
//
// Go 1.23 起 os.Lstat 对 junction 返回 ModeIrregular（不是 ModeSymlink），
// 标准库 filepath.EvalSymlinks 会在这里返回 ENOTDIR；本包必须能正常解析。
func TestEvalSymlinksJunction(t *testing.T) {
	base := t.TempDir()
	targetDir := filepath.Join(base, "target")
	subDir := filepath.Join(targetDir, "sub")
	if err := os.MkdirAll(subDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "file.txt"), []byte("junction"), 0o666); err != nil {
		t.Fatal(err)
	}

	link := mustJunction(t, targetDir)

	realTarget, err := EvalSymlinks(targetDir)
	if err != nil {
		t.Fatalf("EvalSymlinks(target) error: %v", err)
	}

	// junction 作为中间组件：应展开为真实目录下的路径。
	got, err := EvalSymlinks(filepath.Join(link, "sub", "file.txt"))
	if err != nil {
		t.Fatalf("EvalSymlinks(junction\\sub\\file.txt) error: %v", err)
	}
	want := filepath.Join(realTarget, "sub", "file.txt")
	if !strings.EqualFold(got, want) {
		t.Fatalf("EvalSymlinks = %q, want %q", got, want)
	}
	if _, err := os.Stat(got); err != nil {
		t.Fatalf("resolved path not accessible: %v", err)
	}

	// junction 作为最后一个组件：也应展开为真实目录。
	gotDir, err := EvalSymlinks(link)
	if err != nil {
		t.Fatalf("EvalSymlinks(junction) error: %v", err)
	}
	if !strings.EqualFold(gotDir, realTarget) {
		t.Fatalf("EvalSymlinks(junction) = %q, want %q", gotDir, realTarget)
	}
}

// TestEvalSymlinksDirSymlink 验证普通目录符号链接（含相对目标）仍然正常解析，
// 确保重写 walkSymlinks 后没有回归。
func TestEvalSymlinksDirSymlink(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "real")
	subDir := filepath.Join(realDir, "sub")
	if err := os.MkdirAll(subDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "file.txt"), []byte("symlink"), 0o666); err != nil {
		t.Fatal(err)
	}

	realDir, err := EvalSymlinks(realDir)
	if err != nil {
		t.Fatalf("EvalSymlinks(real) error: %v", err)
	}

	// 绝对目标目录符号链接。
	absLink := filepath.Join(base, "abs-link")
	if err := os.Symlink(realDir, absLink); err != nil {
		t.Skipf("当前环境不允许创建符号链接，跳过测试: %v", err)
	}
	got, err := EvalSymlinks(filepath.Join(absLink, "sub", "file.txt"))
	if err != nil {
		t.Fatalf("EvalSymlinks(abs-link\\sub\\file.txt) error: %v", err)
	}
	want := filepath.Join(realDir, "sub", "file.txt")
	if !strings.EqualFold(got, want) {
		t.Fatalf("EvalSymlinks(abs-link) = %q, want %q", got, want)
	}

	// 相对目标目录符号链接（"real" 相对链接所在目录）。
	relLink := filepath.Join(base, "rel-link")
	if err := os.Symlink("real", relLink); err != nil {
		t.Skipf("当前环境不允许创建相对符号链接，跳过测试: %v", err)
	}
	got, err = EvalSymlinks(filepath.Join(relLink, "sub", "file.txt"))
	if err != nil {
		t.Fatalf("EvalSymlinks(rel-link\\sub\\file.txt) error: %v", err)
	}
	if !strings.EqualFold(got, want) {
		t.Fatalf("EvalSymlinks(rel-link) = %q, want %q", got, want)
	}
}

// TestReparseTag 验证 reparseTag 能从 WIN32_FIND_DATA 正确读到重解析点标签。
func TestReparseTag(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target.txt")
	if err := os.WriteFile(target, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("当前环境不允许创建符号链接，跳过测试: %v", err)
	}
	tag, err := reparseTag(link)
	if err != nil {
		t.Fatalf("reparseTag(%q) error: %v", link, err)
	}
	if tag != windows.IO_REPARSE_TAG_SYMLINK {
		t.Fatalf("reparseTag = 0x%X, want 0x%X (IO_REPARSE_TAG_SYMLINK)", tag, windows.IO_REPARSE_TAG_SYMLINK)
	}
}
