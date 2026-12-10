//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 读取 Windows 文件修改时间戳用于产物输出去重对比。

package runtime

import (
	"os"
	"syscall"
)

func artifactChangeTime(info os.FileInfo) [2]int64 {
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok && data != nil {
		return [2]int64{data.LastWriteTime.Nanoseconds(), 0}
	}
	return [2]int64{info.ModTime().UnixNano(), 0}
}
