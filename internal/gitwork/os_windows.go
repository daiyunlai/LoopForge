//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:38:00 +08:00
// Description: 提供 Windows 平台的 Git 工作区文件校验与仓库缓存文件锁实现。

package gitwork

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func openWorkspaceReadOnlyNoFollow(workspace *os.Root, path string) (*os.File, error) {
	info, err := workspace.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlink %s", path)
	}
	return workspace.OpenFile(path, os.O_RDONLY, 0)
}

func tryLinkOpenReviewObject(*os.File, string) bool {
	return false
}

func tryLockRepoCacheFile(f *os.File) (bool, error) {
	var overlapped windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&overlapped,
	)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return false, err
}

func unlockRepoCacheFile(f *os.File) error {
	var overlapped windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &overlapped)
}
