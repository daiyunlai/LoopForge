//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:55:00 +08:00
// Description: Unix 平台自更新后通过 execve 原地重启 Runner 进程。

package main

import (
	"os"
	"syscall"
)

func restartUpdatedRunner(binary string) error {
	return syscall.Exec(binary, os.Args, os.Environ())
}
