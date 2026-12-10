//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 提供 Unix 平台宿主浏览器进程生命周期控制与存活探测实现。

package runtime

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func configureHostBrowserCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func stopHostBrowserProcess(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-exited:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

func killOrphanBrowserPID(pid int) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func platformChromiumCandidates(home string) []string {
	return nil
}
