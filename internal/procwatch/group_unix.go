//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:38:00 +08:00
// Description: 实现 Unix 平台进程组配置、进程树追踪与信号终止逻辑。

package procwatch

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// JobObjectSupported reports whether Windows Job Objects are supported on this host.
func JobObjectSupported() bool {
	return false
}

// HideWindow is a no-op on Unix platforms.
func HideWindow(*exec.Cmd) {}

// ConfigureGroup puts cmd into its own process group and configures Cancel to
// terminate the entire process group.
func ConfigureGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			if err == syscall.ESRCH {
				return os.ErrProcessDone
			}
			return err
		}
		return nil
	}
}

// killGroup makes a kill reach the whole process tree.
func killGroup(cmd *exec.Cmd) {
	ConfigureGroup(cmd)
}

// StartTracker returns a cleanup function that kills the process group after Wait.
func StartTracker(cmd *exec.Cmd) func() {
	return func() {
		if cmd != nil && cmd.Process != nil && cmd.SysProcAttr != nil && cmd.SysProcAttr.Setpgid {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
}

// TerminateGroup sends SIGTERM to the process group, waits grace for done, and
// escalates to SIGKILL.
func TerminateGroup(cmd *exec.Cmd, grace time.Duration, done <-chan struct{}) {
	select {
	case <-done:
		return
	default:
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	pgid := -cmd.Process.Pid
	_ = syscall.Kill(pgid, syscall.SIGTERM)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		_ = syscall.Kill(pgid, syscall.SIGKILL)
	}
}

// KillProcessTree terminates the process group for proc.
func KillProcessTree(proc *os.Process) {
	if proc == nil || proc.Pid <= 0 {
		return
	}
	_ = syscall.Kill(-proc.Pid, syscall.SIGKILL)
}
