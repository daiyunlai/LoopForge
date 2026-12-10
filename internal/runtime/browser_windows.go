//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 提供 Windows 平台宿主浏览器进程控制、存活检测及 Chrome/Edge 探测路径。

package runtime

import (
	"os"
	"os/exec"
	"path/filepath"

	"agentflow/internal/procwatch"
	"golang.org/x/sys/windows"
)

func configureHostBrowserCommand(cmd *exec.Cmd) {
	procwatch.ConfigureGroup(cmd)
}

func stopHostBrowserProcess(cmd *exec.Cmd, _ <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	procwatch.KillProcessTree(cmd.Process)
}

func killOrphanBrowserPID(pid int) {
	if pid <= 0 {
		return
	}
	if proc, err := os.FindProcess(pid); err == nil {
		procwatch.KillProcessTree(proc)
	}
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(handle)
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}

func platformChromiumCandidates(home string) []string {
	var candidates []string
	for _, envDir := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")} {
		if envDir == "" {
			continue
		}
		candidates = append(candidates,
			filepath.Join(envDir, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(envDir, "Chromium", "Application", "chrome.exe"),
			filepath.Join(envDir, "Microsoft", "Edge", "Application", "msedge.exe"),
		)
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		matches, _ := filepath.Glob(filepath.Join(localAppData, "ms-playwright", "chromium-*", "chrome-win*", "chrome.exe"))
		candidates = append(candidates, matches...)
	}
	if home != "" {
		matches, _ := filepath.Glob(filepath.Join(home, "AppData", "Local", "ms-playwright", "chromium-*", "chrome-win*", "chrome.exe"))
		candidates = append(candidates, matches...)
	}
	return candidates
}
