//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:55:00 +08:00
// Description: Windows 平台自更新后移交守护进程或拉起新版 Runner 进程。

package main

import (
	"errors"
	"os"
	"os/exec"
)

func restartUpdatedRunner(binary string) error {
	if os.Getenv("AGENTFLOW_RUNNER_SUPERVISED") == "1" {
		return nil
	}
	cmd := exec.Command(binary, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		return err
	}
	return nil
}
