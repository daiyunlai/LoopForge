//go:build !windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 在 Linux/Unix 下检测 Git index.lock 是否仍被活跃进程持有。

package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	stdruntime "runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func gitIndexLockInUse(ctx context.Context, lockPath string) (inUse, confirmed bool, err error) {
	if stdruntime.GOOS == "linux" {
		return gitIndexLockInUseProc(lockPath)
	}
	lsof, lookupErr := exec.LookPath("lsof")
	if lookupErr != nil {
		return false, false, lookupErr
	}
	cmd := exec.CommandContext(ctx, lsof, "-t", "--", lockPath)
	output, runErr := cmd.CombinedOutput()
	if len(bytes.TrimSpace(output)) > 0 {
		return true, true, nil
	}
	if runErr == nil {
		return false, true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) && exitErr.ExitCode() == 1 {
		return false, true, nil
	}
	return false, false, runErr
}

func gitIndexLockInUseProc(lockPath string) (inUse, confirmed bool, err error) {
	return gitIndexLockHeldUnder("/proc", lockPath, uint32(os.Geteuid()))
}

func gitIndexLockHeldUnder(procRoot, lockPath string, self uint32) (inUse, confirmed bool, err error) {
	want, err := filepath.Abs(lockPath)
	if err != nil {
		return false, false, err
	}
	lock, err := os.Lstat(want)
	if errors.Is(err, os.ErrNotExist) {
		return false, true, nil
	}
	if err != nil {
		return false, false, err
	}
	stat, ok := lock.Sys().(*syscall.Stat_t)
	if !lock.Mode().IsRegular() || !ok {
		return false, false, fmt.Errorf("index lock %s is not a regular file", want)
	}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return false, false, err
	}
	uncertain := false
	foreignOwner := stat.Uid != self
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		held, readErr := fdDirHoldsFile(filepath.Join(procRoot, entry.Name(), "fd"), want, lock)
		if readErr != nil {
			if foreignOwner && !errors.Is(readErr, os.ErrNotExist) && procMayOwnFile(filepath.Join(procRoot, entry.Name()), stat.Uid) {
				uncertain = true
			}
			continue
		}
		if held {
			return true, true, nil
		}
	}
	if uncertain && time.Since(lock.ModTime()) >= gitIndexLockForeignStaleAfter {
		uncertain = false
	}
	return false, !uncertain, nil
}

var gitIndexLockForeignStaleAfter = 30 * time.Minute

func fdDirHoldsFile(dir, want string, lock os.FileInfo) (bool, error) {
	fds, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, fd := range fds {
		link := filepath.Join(dir, fd.Name())
		target, linkErr := os.Readlink(link)
		if linkErr != nil || !strings.HasPrefix(target, "/") {
			continue
		}
		if target == want {
			return true, nil
		}
		if open, statErr := os.Stat(link); statErr == nil && os.SameFile(lock, open) {
			return true, nil
		}
	}
	return false, nil
}

func procMayOwnFile(procDir string, uid uint32) bool {
	status, err := os.ReadFile(filepath.Join(procDir, "status"))
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	for _, line := range strings.Split(string(status), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != "Uid:" {
			continue
		}
		for _, field := range fields[1:] {
			if id, parseErr := strconv.ParseUint(field, 10, 32); parseErr != nil || uint32(id) == uid {
				return true
			}
		}
		return false
	}
	return true
}
