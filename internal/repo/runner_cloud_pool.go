// Author: DaiYunLai
// Created: 2026-12-10 22:25:00 +08:00
// Description: 平台云端执行机器池动态配置与池机器查询、重命名数据访问方法。

package repo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"agentflow/internal/domain"

	"gorm.io/gorm"
)

// ValidCloudPoolMode 校验云端执行池模式取值。
func ValidCloudPoolMode(mode string) bool {
	switch mode {
	case domain.CloudPoolModeEnv, domain.CloudPoolModeOff, domain.CloudPoolModePrefer, domain.CloudPoolModeRequired:
		return true
	default:
		return false
	}
}

// PlatformCloudPoolMode 返回数据库持久化保存的云端执行池模式；空字符串表示沿用环境变量。
func (r *RunnersRepo) PlatformCloudPoolMode() (string, error) {
	if r == nil || r.deps == nil || r.DB == nil {
		return "", nil
	}
	var row platformRunnerSettingsRow
	err := r.DB.Select("cloud_pool_mode").Take(&row, platformRunnerSettingsID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	mode := strings.TrimSpace(row.CloudPoolMode)
	if !ValidCloudPoolMode(mode) {
		return "", nil
	}
	return mode, nil
}

// SetPlatformCloudPoolMode 保存页面动态配置的云端执行池模式，不影响并发上限与特权沙箱设置。
func (r *RunnersRepo) SetPlatformCloudPoolMode(ctx context.Context, mode string, actorUserID int64) error {
	mode = strings.TrimSpace(mode)
	if !ValidCloudPoolMode(mode) {
		return fmt.Errorf("无效的云端执行池模式 %q", mode)
	}
	return upsertColumns(r.DB.WithContext(ctx), "platform_runner_settings", map[string]any{
		"id":              platformRunnerSettingsID,
		"run_limit":       domain.DefaultRunnerRunLimit,
		"cloud_pool_mode": mode,
		"updated_by":      actorUserID,
		"updated_at":      time.Now().UTC(),
	}, []string{"cloud_pool_mode", "updated_by", "updated_at"})
}

// SetPlatformRunnerDisplayName 更新无主平台池机器的显示名称。
func (r *RunnersRepo) SetPlatformRunnerDisplayName(id, name string) error {
	result := r.DB.Model(&runnerRow{}).Where("id = ? AND owner_user_id IS NULL", id).
		Updates(map[string]any{"display_name": name, "updated_at": time.Now().UTC()})
	if result.Error != nil || result.RowsAffected > 0 {
		return result.Error
	}
	var row runnerRow
	if err := r.DB.Select("owner_user_id").Where("id = ?", id).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRunnerNotFound
		}
		return err
	}
	if row.OwnerUserID != nil && *row.OwnerUserID != 0 {
		return ErrRunnerRenameForbidden
	}
	return nil
}

// PoolRunners 返回带有目标池标签的无主执行机器视图。
func (r *RunnersRepo) PoolRunners(label string) []RunnerProjectView {
	label = strings.TrimSpace(label)
	if r == nil || label == "" {
		return nil
	}
	items := r.Runners()
	var matched []domain.Runner
	for _, runner := range items {
		if runner.OwnerUserID != 0 {
			continue
		}
		if slices.ContainsFunc(runner.Labels, func(item string) bool { return strings.TrimSpace(item) == label }) {
			matched = append(matched, runner)
		}
	}
	if len(matched) == 0 {
		return []RunnerProjectView{}
	}
	out := make([]RunnerProjectView, 0, len(matched))
	for _, runner := range matched {
		pub := domain.PublicRunner(runner)
		pub.SharedProjectIDs = nil
		pub.LoginModels = nil
		out = append(out, RunnerProjectView{
			Runner:               pub,
			SupportsConversation: runner.SupportsConversationCLI(),
		})
	}
	return out
}
