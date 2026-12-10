// Author: DaiYunLai
// Created: 2026-12-10 21:45:00 +08:00
// Description: 管理宿主机裸仓库缓存根目录与原生沙箱驱动判定。

package runtime

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"agentflow/internal/domain"
	"agentflow/internal/gitwork"
)

var repositoryCacheRoot atomic.Value

// SetRepositoryCacheRoot uses a private host temporary directory. The cache
// is outside the workspaces and inaccessible to their sandboxes. Namespacing by
// workspace root keeps repository IDs from different deployments separate.
func SetRepositoryCacheRoot(workspaceRoot string) error {
	repositoryCacheRoot.Store("")
	if strings.TrimSpace(workspaceRoot) == "" {
		return nil
	}
	workspace, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return err
	}
	parent := defaultRepositoryCacheParent()
	if err := os.Mkdir(parent, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	if !isOwnedPrivateDir(info, 0o077) {
		return fmt.Errorf("repository cache directory must be private and owned by the running user")
	}
	scope := sha256.Sum256([]byte(workspace))
	repositoryCacheRoot.Store(filepath.Join(parent, fmt.Sprintf("%x", scope[:16])))
	return nil
}

// RepositoryCacheRoot is the host path selected by SetRepositoryCacheRoot.
func RepositoryCacheRoot() string {
	root, _ := repositoryCacheRoot.Load().(string)
	return root
}

// NativeSandboxDriver reports whether driver is the OS process sandbox, whose
// workspaces see the host filesystem read-only.
func NativeSandboxDriver(driver string) bool {
	switch strings.TrimSpace(driver) {
	case domain.SandboxDriverNative, domain.SandboxDriverSeatbelt, domain.SandboxDriverBwrap, domain.SandboxDriverWinJob:
		return true
	}
	return false
}

// WithRepositoryCacheFor lets host-side checkout preparation reuse a private
// cache. A checkout explicitly executed inside a workspace keeps that
// workspace's Git transport and network policy.
func WithRepositoryCacheFor(ctx context.Context, driver string) context.Context {
	if gitwork.HasWorkspaceExecutor(ctx) || (!NativeSandboxDriver(driver) && strings.TrimSpace(driver) != domain.SandboxDriverDocker) {
		return ctx
	}
	return gitwork.WithRepositoryCache(ctx, RepositoryCacheRoot())
}

// WithRepositoryCacheIn is WithRepositoryCacheFor the driver of sb.
func WithRepositoryCacheIn(ctx context.Context, sb Sandbox) context.Context {
	if sb == nil {
		return ctx
	}
	return WithRepositoryCacheFor(ctx, sandboxDriver(sb))
}
