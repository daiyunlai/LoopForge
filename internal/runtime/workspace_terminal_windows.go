//go:build windows

// Author: DaiYunLai
// Created: 2026-12-10 21:42:00 +08:00
// Description: 提供 Windows 平台 TerminalPool 类型占位实现以保持跨平台编译兼容。

package runtime

import (
	"context"
	"fmt"
	"sync"

	"agentflow/internal/domain"
)

// TerminalPool owns transient PTYs on Unix execution machines. Windows native
// runners do not currently expose browser-based interactive PTY sessions.
type TerminalPool struct {
	mu       sync.Mutex
	sessions map[string]struct{}
}

type TerminalResult struct {
	ID     string `json:"id"`
	Data   []byte `json:"data,omitempty"`
	Exited bool   `json:"exited"`
}

// TerminalGitCredentials contains only the credentials of the terminal's caller.
type TerminalGitCredentials struct {
	HTTPS   map[string]domain.GitHTTPExecutionCredential
	SSHKeys map[string]string
}

func (p *TerminalPool) Handle(_, _ string, _ domain.WorkspaceTerminalRequest, release func()) (TerminalResult, error) {
	if release != nil {
		release()
	}
	return TerminalResult{}, fmt.Errorf("Windows 原生执行机器暂不支持网页交互式 PTY 终端，请在本机终端打开工作区目录")
}

func (p *TerminalPool) HandleSandbox(_ context.Context, _ Sandbox, _ string, _ domain.WorkspaceTerminalRequest, release func()) (TerminalResult, error) {
	if release != nil {
		release()
	}
	return TerminalResult{}, fmt.Errorf("Windows 原生执行机器暂不支持网页交互式 PTY 终端，请在本机终端打开工作区目录")
}

func (p *TerminalPool) HandleSandboxWithGit(_ context.Context, _ Sandbox, _ string, _ domain.WorkspaceTerminalRequest, release func(), _ TerminalGitCredentials) (TerminalResult, error) {
	if release != nil {
		release()
	}
	return TerminalResult{}, fmt.Errorf("Windows 原生执行机器暂不支持网页交互式 PTY 终端，请在本机终端打开工作区目录")
}

func (p *TerminalPool) CloseScope(string) {}

func (p *TerminalPool) Active() bool { return false }

func (p *TerminalPool) HasScope(string) bool { return false }

func (p *TerminalPool) HasRunScope(string) bool { return false }
