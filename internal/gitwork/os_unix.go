//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:38:00 +08:00
// Description: 提供 Unix 平台的 Git 工作区安全打开、硬链接和文件锁实现。

package gitwork

import (
	"os"
	"runtime"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

func openWorkspaceReadOnlyNoFollow(workspace *os.Root, path string) (*os.File, error) {
	return workspace.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

func tryLinkOpenReviewObject(file *os.File, target string) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	fdPath := "/proc/self/fd/" + strconv.FormatUint(uint64(file.Fd()), 10)
	return unix.Linkat(unix.AT_FDCWD, fdPath, unix.AT_FDCWD, target, unix.AT_SYMLINK_FOLLOW) == nil
}

func tryLockRepoCacheFile(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == nil {
		return true, nil
	}
	if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
		return false, nil
	}
	return false, err
}

func unlockRepoCacheFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
