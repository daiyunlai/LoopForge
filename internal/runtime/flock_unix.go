//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 提供 Unix 平台非阻塞文件锁与解锁实现。

package runtime

import (
	"os"
	"syscall"
)

func tryFlockFile(f *os.File, exclusive bool) (bool, error) {
	mode := syscall.LOCK_SH
	if exclusive {
		mode = syscall.LOCK_EX
	}
	err := syscall.Flock(int(f.Fd()), mode|syscall.LOCK_NB)
	if err == nil {
		return true, nil
	}
	if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
		return false, nil
	}
	return false, err
}

func funlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
