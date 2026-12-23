package symlink

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func evalSymlinks(path string) (string, error) {
	newpath, err := walkSymlinks(path)
	if err != nil {
		return "", err
	}
	return toNorm(newpath, normBase)
}

// normVolumeName is like VolumeName, but makes drive letter upper case.
// result of EvalSymlinks must be unique, so we have
// EvalSymlinks(`c:\a`) == EvalSymlinks(`C:\a`).
func normVolumeName(path string) string {
	volume := filepath.VolumeName(path)

	if len(volume) > 2 { // isUNC
		return volume
	}

	return strings.ToUpper(volume)
}

// normBase returns the last element of path with correct case.
func normBase(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}

	var data windows.Win32finddata

	h, err := windows.FindFirstFile(p, &data)
	if err != nil {
		return "", err
	}
	windows.FindClose(h)

	return windows.UTF16ToString(data.FileName[:]), nil
}

// baseIsDotDot reports whether the last element of path is "..".
// The given path should be 'Clean'-ed in advance.
func baseIsDotDot(path string) bool {
	i := strings.LastIndexByte(path, os.PathSeparator)
	return path[i+1:] == ".."
}

// toNorm returns the normalized path that is guaranteed to be unique.
// It should accept the following formats:
//   - UNC paths                              (e.g \\server\share\foo\bar)
//   - absolute paths                         (e.g C:\foo\bar)
//   - relative paths begin with drive letter (e.g C:foo\bar, C:..\foo\bar, C:.., C:.)
//   - relative paths begin with '\'          (e.g \foo\bar)
//   - relative paths begin without '\'       (e.g foo\bar, ..\foo\bar, .., .)
//
// The returned normalized path will be in the same form (of 5 listed above) as the input path.
// If two paths A and B are indicating the same file with the same format, toNorm(A) should be equal to toNorm(B).
func toNorm(path string, normBase func(string) (string, error)) (string, error) {
	if path == "" {
		return path, nil
	}

	volume := normVolumeName(path)
	path = path[len(volume):]

	// skip special cases
	if path == "" || path == "." || path == `\` {
		return volume + path, nil
	}

	var normPath string

	for {
		if baseIsDotDot(path) {
			normPath = path + `\` + normPath

			break
		}

		name, err := normBase(volume + path)
		if err != nil {
			return "", err
		}

		normPath = name + `\` + normPath

		i := strings.LastIndexByte(path, os.PathSeparator)
		if i == -1 {
			break
		}
		if i == 0 { // `\Go` or `C:\Go`
			normPath = `\` + normPath

			break
		}

		path = path[:i]
	}

	normPath = normPath[:len(normPath)-1] // remove trailing '\'

	return volume + normPath, nil
}

// maxSymlinkIter 是解析链接的最大次数，防止链接成环时死循环。
const maxSymlinkIter = 255

// volumeNameLen 返回 path 的卷名长度。
func volumeNameLen(path string) int {
	return len(filepath.VolumeName(path))
}

// walkSymlinks 逐个解析 path 中的符号链接与 Windows 目录联接（junction / mount point）。
//
// 遍历方式与 path/filepath 的 walkSymlinks 保持一致：从卷名之后开始，不会把
// "C:" 这类盘符当作路径组件去 Lstat（旧实现会，当前目录位于链接中时可能死循环）。
//
// 与标准库的差异：Go 1.23 起（GODEBUG winsymlink=1，默认）os.Lstat 不再把
// Windows 目录联接（IO_REPARSE_TAG_MOUNT_POINT）标记为 os.ModeSymlink，而是
// 返回 os.ModeIrregular；标准库的 filepath.EvalSymlinks 因此不再解析 junction。
// 这里通过 readLink 结合重解析点标签识别 junction，保证链接能被展开为真实路径。
func walkSymlinks(path string) (string, error) {
	volLen := volumeNameLen(path)
	pathSeparator := string(os.PathSeparator)

	if volLen < len(path) && os.IsPathSeparator(path[volLen]) {
		volLen++
	}
	vol := path[:volLen]
	dest := vol
	linksWalked := 0
	originalPath := path

	for start, end := volLen, volLen; start < len(path); start = end {
		for start < len(path) && os.IsPathSeparator(path[start]) {
			start++
		}
		end = start
		for end < len(path) && !os.IsPathSeparator(path[end]) {
			end++
		}

		// On Windows, "." can be a symlink.
		// We look it up, and use the value if it is absolute.
		// If not, we just return ".".
		isWindowsDot := path[volumeNameLen(path):] == "."

		// The next path component is in path[start:end].
		if end == start {
			// No more path components.
			break
		} else if path[start:end] == "." && !isWindowsDot {
			// Ignore path component ".".
			continue
		} else if path[start:end] == ".." {
			// Back up to previous component if possible.
			// Note that volLen includes any leading slash.

			// Set r to the index of the last slash in dest,
			// after the volume.
			var r int
			for r = len(dest) - 1; r >= volLen; r-- {
				if os.IsPathSeparator(dest[r]) {
					break
				}
			}
			if r < volLen || dest[r+1:] == ".." {
				// Either path has no slashes
				// (it's empty or just "C:\")
				// or it ends in a ".." we had to keep.
				// Either way, keep this "..".
				if len(dest) > volLen {
					dest += pathSeparator
				}
				dest += ".."
			} else {
				// Discard everything since the last slash.
				dest = dest[:r]
			}
			continue
		}

		// Ordinary path component. Add it to result.

		if len(dest) > volumeNameLen(dest) && !os.IsPathSeparator(dest[len(dest)-1]) {
			dest += pathSeparator
		}

		dest += path[start:end]

		// Resolve symlink (or Windows directory junction).

		fi, err := os.Lstat(dest)
		if err != nil {
			return "", err
		}

		link, isLink, err := readLink(dest, fi)
		if err != nil {
			return "", err
		}
		if !isLink {
			if !fi.Mode().IsDir() && end < len(path) {
				return "", syscall.ENOTDIR
			}
			continue
		}

		// Found symlink.

		linksWalked++
		if linksWalked > maxSymlinkIter {
			return "", errors.New("too many links in " + originalPath)
		}

		if isWindowsDot && !isAbs(link) {
			// On Windows, if "." is a relative symlink,
			// just return ".".
			break
		}

		path = link + path[end:]

		v := volumeNameLen(link)
		if v > 0 {
			// Symlink to drive name is an absolute path.
			if v < len(link) && os.IsPathSeparator(link[v]) {
				v++
			}
			vol = link[:v]
			dest = vol
			end = len(vol)
		} else if len(link) > 0 && os.IsPathSeparator(link[0]) {
			// Symlink to absolute path.
			dest = link[:1]
			end = 1
			vol = link[:1]
			volLen = 1
		} else {
			// Symlink to relative path; replace last
			// path component in dest.
			var r int
			for r = len(dest) - 1; r >= volLen; r-- {
				if os.IsPathSeparator(dest[r]) {
					break
				}
			}
			if r < volLen {
				dest = vol
			} else {
				dest = dest[:r]
			}
			end = 0
		}
	}
	return filepath.Clean(dest), nil
}

// readLink 判断 fi 对应的文件是否为需要展开的链接，并返回链接目标。
//
// Go 1.23 起（GODEBUG winsymlink=1，默认），os.Lstat 对 Windows 目录联接
// （IO_REPARSE_TAG_MOUNT_POINT）返回 os.ModeIrregular，不再标记
// os.ModeSymlink。这里结合重解析点标签识别 junction，使其与符号链接一样被展开，
// 保证 EvalSymlinks 的“解析真实路径后再校验根目录”逻辑不会失效。
func readLink(name string, fi os.FileInfo) (link string, isLink bool, err error) {
	if fi.Mode()&os.ModeSymlink != 0 {
		link, err = os.Readlink(name)
		if err != nil {
			return "", false, err
		}
		return link, true, nil
	}
	attr, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok || attr.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return "", false, nil
	}
	tag, err := reparseTag(name)
	if err != nil {
		return "", false, err
	}
	if tag != windows.IO_REPARSE_TAG_SYMLINK && tag != windows.IO_REPARSE_TAG_MOUNT_POINT {
		// 其它重解析点（云占位、去重等）不重定向命名空间，按普通文件/目录处理。
		return "", false, nil
	}
	link, err = os.Readlink(name)
	if err != nil {
		return "", false, err
	}
	return link, true, nil
}

// reparseTag 返回 path 的重解析点标签（来自 WIN32_FIND_DATA.Reserved0）。
func reparseTag(path string) (uint32, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(p, &d)
	if err != nil {
		return 0, &os.PathError{Op: "FindFirstFile", Path: path, Err: err}
	}
	windows.FindClose(h)
	return d.Reserved0, nil
}

func isDriveOrRoot(p string) bool {
	if p == string(filepath.Separator) {
		return true
	}

	length := len(p)
	if length >= 2 {
		if p[length-1] == ':' && (('a' <= p[length-2] && p[length-2] <= 'z') || ('A' <= p[length-2] && p[length-2] <= 'Z')) {
			return true
		}
	}
	return false
}

// isAbs is a platform-specific wrapper for filepath.IsAbs. On Windows,
// golang filepath.IsAbs does not consider a path \windows\system32 as absolute
// as it doesn't start with a drive-letter/colon combination. However, in
// docker we need to verify things such as WORKDIR /windows/system32 in
// a Dockerfile (which gets translated to \windows\system32 when being processed
// by the daemon. This SHOULD be treated as absolute from a docker processing
// perspective.
func isAbs(path string) bool {
	if filepath.IsAbs(path) || len(path) > 0 && os.IsPathSeparator(path[0]) {
		return true
	}
	return false
}
