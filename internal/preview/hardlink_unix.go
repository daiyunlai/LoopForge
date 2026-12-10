//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:38:00 +08:00
// Description: 检查 Unix 文件是否存在多个硬链接以避免预览归档越权导出。

package preview

import (
	"os"
	"syscall"
)

func hasMultipleHardlinks(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink > 1
}
