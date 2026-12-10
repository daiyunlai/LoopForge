//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:38:00 +08:00
// Description: 提供 Windows 平台预览归档硬链接检查的兼容实现。

package preview

import "os"

func hasMultipleHardlinks(os.FileInfo) bool {
	return false
}
