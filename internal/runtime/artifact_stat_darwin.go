// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 读取 macOS 文件状态变更时间戳用于产物输出去重对比。

package runtime

import (
	"os"
	"syscall"
)

func artifactChangeTime(info os.FileInfo) [2]int64 {
	ts := info.Sys().(*syscall.Stat_t).Ctimespec
	return [2]int64{int64(ts.Sec), int64(ts.Nsec)}
}
