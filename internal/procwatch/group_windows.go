//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:38:00 +08:00
// Description: 实现 Windows Job Object 进程树绑定与整树强杀清理逻辑。

package procwatch

import (
	"os"
	"os/exec"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// JobObjectSupported probes whether the host permits creating and configuring
// an anonymous Windows Job Object with kill-on-close semantics.
func JobObjectSupported() bool {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(job)
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	return err == nil
}

// HideWindow prevents Windows from flashing or opening a new console window
// when launching background CLI, git, or helper subprocesses.
func HideWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &windows.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

// ConfigureGroup places cmd into a new Windows process group and cancels the
// whole process tree when the context ends.
func ConfigureGroup(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	HideWindow(cmd)
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		KillProcessTree(cmd.Process)
		return nil
	}
}

func killGroup(cmd *exec.Cmd) {
	ConfigureGroup(cmd)
}

// StartTracker binds a newly started cmd.Process into a Windows Job Object so
// all descendant processes (including cmd.exe / node.exe / MCP children) are
// terminated together when cleanup runs.
func StartTracker(cmd *exec.Cmd) func() {
	if cmd == nil || cmd.Process == nil || cmd.Process.Pid <= 0 {
		return func() {}
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return func() { KillProcessTree(cmd.Process) }
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return func() { KillProcessTree(cmd.Process) }
	}
	procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return func() { KillProcessTree(cmd.Process) }
	}
	assignErr := windows.AssignProcessToJobObject(job, procHandle)
	_ = windows.CloseHandle(procHandle)
	if assignErr != nil {
		_ = windows.CloseHandle(job)
		return func() { KillProcessTree(cmd.Process) }
	}
	return func() {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
}

// TerminateGroup kills the process tree for cmd unless done is already closed.
func TerminateGroup(cmd *exec.Cmd, _ time.Duration, done <-chan struct{}) {
	select {
	case <-done:
		return
	default:
	}
	if cmd == nil || cmd.Process == nil {
		return
	}
	KillProcessTree(cmd.Process)
}

// KillProcessTree terminates proc and any descendants via taskkill /T /F.
func KillProcessTree(proc *os.Process) {
	if proc == nil || proc.Pid <= 0 {
		return
	}
	killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(proc.Pid))
	HideWindow(killCmd)
	_ = killCmd.Run()
	_ = proc.Kill()
}
