// Author: DaiYunLai
// Created: 2026-12-10 22:42:00 +08:00
// Description: 验证平台云端执行池配置持久化、池机器重命名与查询方法。

package repo

import (
	"context"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestPlatformCloudPoolModePreservesOtherSettings(t *testing.T) {
	t.Parallel()
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	mode, err := s.PlatformCloudPoolMode()
	if err != nil || mode != "" {
		t.Fatalf("initial mode = %q, err=%v", mode, err)
	}
	if err := s.SetPlatformRunnerRunLimit(6, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPlatformRunnerPrivilegedSandbox(context.Background(), true, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPlatformCloudPoolMode(context.Background(), domain.CloudPoolModeRequired, 11); err != nil {
		t.Fatal(err)
	}
	if got, err := s.PlatformCloudPoolMode(); err != nil || got != domain.CloudPoolModeRequired {
		t.Fatalf("mode = %q, err=%v", got, err)
	}
	if limit := s.PlatformRunnerRunLimit(); limit != 6 {
		t.Fatalf("cloud pool write overwrote run_limit = %d", limit)
	}
	if allowed, err := s.PlatformRunnerPrivilegedSandbox(context.Background()); err != nil || !allowed {
		t.Fatalf("cloud pool write overwrote privileged sandbox = %v, err=%v", allowed, err)
	}
	if err := s.SetPlatformCloudPoolMode(context.Background(), "invalid", 11); err == nil {
		t.Fatal("invalid cloud pool mode accepted")
	}
}

func TestPlatformPoolRunnersAndRename(t *testing.T) {
	t.Parallel()
	s, err := OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	now := time.Now().UTC()
	for _, r := range []domain.Runner{
		{ID: "pool-1", Name: "Pool Node 1", OwnerUserID: 0, Status: domain.RunnerStatusOnline, Labels: []string{domain.DefaultCloudPoolLabel}, CreatedAt: now},
		{ID: "pool-other", Name: "Other Pool", OwnerUserID: 0, Status: domain.RunnerStatusOnline, Labels: []string{"other-label"}, CreatedAt: now},
		{ID: "personal-1", Name: "Personal", OwnerUserID: 7, Status: domain.RunnerStatusOnline, Labels: []string{domain.DefaultCloudPoolLabel}, CreatedAt: now},
	} {
		if err := s.PutRunner(r); err != nil {
			t.Fatal(err)
		}
	}
	pool := s.PoolRunners(domain.DefaultCloudPoolLabel)
	if len(pool) != 1 || pool[0].ID != "pool-1" {
		t.Fatalf("PoolRunners = %+v", pool)
	}
	if err := s.SetPlatformRunnerDisplayName("pool-1", "Renamed Pool"); err != nil {
		t.Fatal(err)
	}
	if got, ok := s.Runner("pool-1"); !ok || got.Name != "Renamed Pool" {
		t.Fatalf("renamed pool runner = %+v, ok=%v", got, ok)
	}
	if err := s.SetPlatformRunnerDisplayName("personal-1", "Steal"); err != ErrRunnerRenameForbidden {
		t.Fatalf("renaming personal runner got %v, want ErrRunnerRenameForbidden", err)
	}
	if err := s.SetPlatformRunnerDisplayName("missing", "X"); err != ErrRunnerNotFound {
		t.Fatalf("renaming missing runner got %v, want ErrRunnerNotFound", err)
	}
}
