// Author: DaiYunLai
// Created: 2026-12-10 22:32:00 +08:00
// Description: 平台云端执行机器池 HTTP 接口与池绑定辅助函数。

package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"agentflow/internal/domain"
	"agentflow/internal/repo"

	"github.com/gin-gonic/gin"
)

func readPoolBindFlag(r *http.Request) (bool, error) {
	if r == nil || r.Body == nil || r.Body == http.NoBody {
		return false, nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		return false, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return false, nil
	}
	var input struct {
		Pool bool `json:"pool"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return false, err
	}
	return input.Pool, nil
}

func (h *runnersHandlers) activeCloudPoolLabel() string {
	if h != nil && h.engine != nil {
		return h.engine.ActiveCloudPoolLabel()
	}
	return domain.DefaultCloudPoolLabel
}

func (h *runnersHandlers) effectiveCloudPoolState() (configured bool, required bool) {
	if h != nil && h.engine != nil {
		pool := h.engine.EffectiveCloudPool()
		return strings.TrimSpace(pool.Label) != "" && len(pool.Projects) > 0, pool.Required
	}
	if h != nil && h.repo != nil {
		mode, err := h.repo.PlatformCloudPoolMode()
		if err == nil {
			switch mode {
			case domain.CloudPoolModePrefer:
				return true, false
			case domain.CloudPoolModeRequired:
				return true, true
			case domain.CloudPoolModeOff:
				return false, false
			}
		}
	}
	return false, false
}

// platformRunnerCloudPoolSet toggles the dynamic platform cloud runner pool
// mode ("off", "prefer", or "required") without requiring a server restart.
// 路由: g.PUT("/api/runners/platform/cloud-pool", api.runners.platformRunnerCloudPoolSet)
func (h *runnersHandlers) platformRunnerCloudPoolSet(c *gin.Context) {
	if !h.platformAdminWrite(c) {
		return
	}
	user, ok := h.requestUser(c.Request, true)
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "只有平台管理员可以执行该操作"})
		return
	}
	var input struct {
		Mode string `json:"mode"`
	}
	if !decode(c, &input) {
		return
	}
	mode := strings.TrimSpace(input.Mode)
	if mode == "" || !repo.ValidCloudPoolMode(mode) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "mode 需为 off、prefer 或 required"})
		return
	}
	if err := h.repo.SetPlatformCloudPoolMode(c.Request.Context(), mode, user.ID); err != nil {
		respond(c, err)
		return
	}
	if h.engine != nil && (mode == domain.CloudPoolModePrefer || mode == domain.CloudPoolModeRequired) {
		h.engine.PromoteQueuedRunsAsync()
	}
	status, err := h.platformRunnerStatus(c.Request.Context(), strings.TrimSpace(c.Query("projectId")), true)
	if err != nil {
		respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"platformRunner": status,
		"cloudPool":      gin.H{"configured": status.CloudPool, "online": status.CloudPoolOnline},
		"poolRunners":    h.repo.PoolRunners(h.activeCloudPoolLabel()),
	})
}
