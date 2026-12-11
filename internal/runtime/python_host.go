// Author: DaiYunLai
// Created: 2026-12-11 08:35:00 +08:00
// Description: 在 Windows 上跳过 Microsoft Store 假占位并定位真实 Python 3 解释器，重写 Hook 启动命令。

package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"agentflow/internal/procwatch"
)

var (
	hostPythonMu          sync.Mutex
	hostPythonCachedEnv   string
	hostPythonCachedExe   string
	hostPythonCachedReady bool
)

type pythonCandidate struct {
	exe    string
	prefix []string
}

func resolveHostPython3(ctx context.Context) (string, error) {
	if goruntime.GOOS != "windows" {
		check := exec.CommandContext(ctx, "python3", "-c", "import json,urllib.request")
		if err := check.Run(); err != nil {
			return "", err
		}
		return "python3", nil
	}
	pathEnv := os.Getenv("PATH")
	hostPythonMu.Lock()
	if hostPythonCachedReady && hostPythonCachedEnv == pathEnv {
		if info, err := os.Stat(hostPythonCachedExe); err == nil && info.Mode().IsRegular() {
			cached := hostPythonCachedExe
			hostPythonMu.Unlock()
			return cached, nil
		}
		hostPythonCachedReady = false
	}
	hostPythonMu.Unlock()

	candidates := collectWindowsPythonCandidates(pathEnv)
	var lastErr error
	const probeScript = "import sys,json,urllib.request; assert sys.version_info[0]>=3; print(sys.executable)"
	for _, cand := range candidates {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		args := append(append([]string(nil), cand.prefix...), "-c", probeScript)
		cmd := exec.CommandContext(probeCtx, cand.exe, args...)
		procwatch.HideWindow(cmd)
		out, err := cmd.Output()
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		resolved := strings.TrimSpace(strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")[0])
		if isUsableWindowsPythonExe(resolved) {
			hostPythonMu.Lock()
			hostPythonCachedEnv, hostPythonCachedExe, hostPythonCachedReady = pathEnv, resolved, true
			hostPythonMu.Unlock()
			return resolved, nil
		}
		if isUsableWindowsPythonExe(cand.exe) {
			hostPythonMu.Lock()
			hostPythonCachedEnv, hostPythonCachedExe, hostPythonCachedReady = pathEnv, cand.exe, true
			hostPythonMu.Unlock()
			return cand.exe, nil
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("未找到可用的 Python 3（已跳过 Microsoft Store 占位符）")
	}
	return "", lastErr
}

func isWindowsAppsPath(p string) bool {
	return strings.Contains(strings.ToLower(strings.ReplaceAll(p, `\`, "/")), "/microsoft/windowsapps")
}

func isUsableWindowsPythonExe(p string) bool {
	p = strings.TrimSpace(p)
	if p == "" || isWindowsAppsPath(p) || !strings.EqualFold(filepath.Ext(p), ".exe") {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func collectWindowsPythonCandidates(pathEnv string) []pythonCandidate {
	var out []pythonCandidate
	seen := map[string]bool{}
	add := func(exe string, prefix ...string) {
		exe = strings.TrimSpace(exe)
		if exe == "" || isWindowsAppsPath(exe) {
			return
		}
		info, err := os.Stat(exe)
		if err != nil || !info.Mode().IsRegular() {
			return
		}
		key := strings.ToLower(exe) + "\x00" + strings.Join(prefix, " ")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, pythonCandidate{exe: exe, prefix: prefix})
	}

	var pyLaunchers []string
	for _, dir := range filepath.SplitList(pathEnv) {
		dir = strings.TrimSpace(dir)
		if dir == "" || isWindowsAppsPath(dir) {
			continue
		}
		for _, name := range []string{"python3.exe", "python.exe", "python3.cmd", "python3.bat", "python.cmd", "python.bat"} {
			add(filepath.Join(dir, name))
		}
		pyLauncher := filepath.Join(dir, "py.exe")
		if info, err := os.Stat(pyLauncher); err == nil && info.Mode().IsRegular() {
			pyLaunchers = append(pyLaunchers, pyLauncher)
		}
	}
	for _, pyLauncher := range pyLaunchers {
		add(pyLauncher, "-3")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, "AppData", "Local", "Python", "bin", "python.exe"))
		add(filepath.Join(home, ".pyenv", "pyenv-win", "shims", "python.bat"))
		if matches, globErr := filepath.Glob(filepath.Join(home, "AppData", "Local", "Programs", "Python", "Python3*", "python.exe")); globErr == nil {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				add(m)
			}
		}
	}
	return out
}

func windowsPythonCommandPrefix(pyExe string) string {
	pyExe = strings.TrimSpace(pyExe)
	if pyExe == "" {
		return "python"
	}
	slash := strings.ReplaceAll(pyExe, `\`, "/")
	if !strings.ContainsAny(slash, " \t") {
		return slash
	}
	idx := strings.LastIndexByte(slash, '/')
	if idx >= 0 {
		return slash[idx+1:]
	}
	return slash
}

func windowsPythonScriptLaunch(pyExe, scriptPath string) string {
	return windowsPythonCommandPrefix(pyExe) + ` "` + strings.ReplaceAll(scriptPath, `\`, "/") + `"`
}

func rewriteWindowsCodexPythonHookArg(arg, pyExe string) string {
	if !strings.Contains(arg, "hooks.PreToolUse=") || !strings.Contains(arg, "python3 ") {
		return arg
	}
	prefix := windowsPythonCommandPrefix(pyExe)
	arg = strings.ReplaceAll(arg, `python3 \"`, prefix+` \"`)
	arg = strings.ReplaceAll(arg, `python3 "`, prefix+` "`)
	for {
		idx := strings.Index(arg, `python3 '`)
		if idx < 0 {
			break
		}
		rest := arg[idx+len(`python3 '`):]
		end := strings.IndexByte(rest, '\'')
		if end < 0 {
			break
		}
		path := rest[:end]
		replacement := prefix + ` \"` + path + `\"`
		arg = arg[:idx] + replacement + rest[end+1:]
	}
	return arg
}
