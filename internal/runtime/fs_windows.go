//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 提供 Windows 平台文件安全打开、目录检查、子进程转发与可执行文件查找实现。

package runtime

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func openRegularNoFollow(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlink %s", path)
	}
	return os.Open(path)
}

func openRootRegularNonBlock(base *os.Root, path string) (*os.File, error) {
	return base.OpenFile(path, os.O_RDONLY, 0)
}

func isOwnedPrivateDir(info os.FileInfo, _ os.FileMode) bool {
	return info != nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

func defaultRepositoryCacheParent() string {
	return filepath.Join(os.TempDir(), ".loopforge-repository-cache")
}

func fileIdentityNumbers(info os.FileInfo) (dev, ino uint64, ok bool) {
	if info == nil {
		return 0, 0, false
	}
	return 0, uint64(info.ModTime().UnixNano()), true
}

func execReplaceProcess(binary string, argv, env []string) error {
	var args []string
	if len(argv) > 1 {
		args = argv[1:]
	}
	cmd := exec.Command(binary, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = env
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	os.Exit(0)
	return nil
}

func isArgTooLongError(error) bool {
	return false
}

func syncDirectory(string) error {
	return nil
}

func lookupExecutableInDir(dir, name string) (string, bool) {
	if filepath.Ext(name) != "" {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, true
		}
		return "", false
	}
	exts := []string{".exe", ".cmd", ".bat"}
	if raw := strings.TrimSpace(os.Getenv("PATHEXT")); raw != "" {
		exts = nil
		for _, ext := range strings.Split(raw, ";") {
			if ext = strings.TrimSpace(ext); ext != "" {
				exts = append(exts, strings.ToLower(ext))
			}
		}
	}
	for _, ext := range exts {
		candidate := filepath.Join(dir, name+ext)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate, true
		}
	}
	return "", false
}
