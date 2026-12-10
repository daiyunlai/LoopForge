//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 在 Windows 下通过独占文件探测检测 Git index.lock 是否仍被占用。

package runtime

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func gitIndexLockInUse(_ context.Context, lockPath string) (inUse, confirmed bool, err error) {
	ptr, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return false, false, err
	}
	handle, err := windows.CreateFile(
		ptr,
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err == nil {
		_ = windows.CloseHandle(handle)
		return false, true, nil
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return false, true, nil
	}
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return true, true, nil
	}
	return false, false, err
}
