//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 提供 Unix 平台文件打开安全标志、属主校验、inode 提取与进程替换实现。

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func openRegularNoFollow(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

func openRootRegularNonBlock(base *os.Root, path string) (*os.File, error) {
	return base.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

func isOwnedPrivateDir(info os.FileInfo, disallowedPermMask os.FileMode) bool {
	if info == nil || !info.IsDir() {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&disallowedPermMask == 0
}

func defaultRepositoryCacheParent() string {
	return "/tmp/.loopforge-repository-cache-" + itoaEuid()
}

func itoaEuid() string {
	return stringFromInt(os.Geteuid())
}

func stringFromInt(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func fileIdentityNumbers(info os.FileInfo) (dev, ino uint64, ok bool) {
	if info == nil {
		return 0, 0, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return uint64(stat.Dev), stat.Ino, true
}

func execReplaceProcess(binary string, argv, env []string) error {
	return syscall.Exec(binary, argv, env)
}

func isArgTooLongError(err error) bool {
	return errors.Is(err, syscall.E2BIG)
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func lookupExecutableInDir(dir, name string) (string, bool) {
	candidate := filepath.Join(dir, name)
	if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
		return candidate, true
	}
	return "", false
}

func splitNonEmptyPathExt(raw string) []string {
	var out []string
	for _, ext := range filepath.SplitList(raw) {
		if ext = strings.TrimSpace(ext); ext != "" {
			out = append(out, ext)
		}
	}
	return out
}
