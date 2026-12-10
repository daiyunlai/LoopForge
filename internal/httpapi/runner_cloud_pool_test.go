// Author: DaiYunLai
// Created: 2026-12-10 22:42:00 +08:00
// Description: 验证页面签发池绑定码、池机器注册入池、模式开关及池机器管理的 HTTP 接口。

package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func TestPlatformCloudPoolBindAndManage(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	member := domain.User{ID: 88, LoginName: "pool-member"}
	if err := f.s.PutUser(member); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.GrantPlatformAdmin(f.user.LoginName); err != nil {
		t.Fatal(err)
	}
	const origin = "http://localhost"
	reqWith := func(user domain.User, method, path, reqOrigin, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req = authedRequest(t, req, user)
		req.Header.Set("Origin", reqOrigin)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s (%s) got %d, want %d: %s", method, path, user.LoginName, rec.Code, want, rec.Body.String())
		}
		return rec
	}

	// Non-admin cannot issue pool bind codes or change cloud pool mode.
	reqWith(member, http.MethodPost, "/api/runners/bind-codes", origin, `{"pool":true}`, http.StatusForbidden)
	reqWith(member, http.MethodPut, "/api/runners/platform/cloud-pool", origin, `{"mode":"prefer"}`, http.StatusForbidden)
	// Admin without Origin is rejected.
	reqWith(f.user, http.MethodPost, "/api/runners/bind-codes", "", `{"pool":true}`, http.StatusForbidden)
	reqWith(f.user, http.MethodPut, "/api/runners/platform/cloud-pool", "", `{"mode":"prefer"}`, http.StatusForbidden)

	// Admin issues a pool bind code.
	bindRec := reqWith(f.user, http.MethodPost, "/api/runners/bind-codes", origin, `{"pool":true}`, http.StatusOK)
	var issued struct {
		Code string `json:"code"`
		Pool bool   `json:"pool"`
	}
	if err := json.Unmarshal(bindRec.Body.Bytes(), &issued); err != nil || issued.Code == "" || !issued.Pool {
		t.Fatalf("unexpected bind code response: %s", bindRec.Body.String())
	}

	// Register machine with the pool bind code: owner=0, pool label attached, pool auto-enabled.
	regRec := requestWithHeaders(t, f.h, http.MethodPost, "/runners/register", map[string]any{
		"name": "pool-worker-1", "version": domain.RunnerVersionConversationCLI,
		"runtimes": []domain.RunnerRuntime{{Provider: "codex", Status: domain.RuntimeStatusOnline}},
	}, map[string]string{"X-Bootstrap-Token": issued.Code})
	var registered struct {
		RunnerID     string `json:"runnerId"`
		SessionToken string `json:"sessionToken"`
	}
	if regRec.Code != http.StatusOK || json.Unmarshal(regRec.Body.Bytes(), &registered) != nil || registered.RunnerID == "" {
		t.Fatalf("pool register failed: %d %s", regRec.Code, regRec.Body.String())
	}

	stored, ok := f.s.Runner(registered.RunnerID)
	if !ok || stored.OwnerUserID != 0 || !slices.Contains(stored.Labels, domain.DefaultCloudPoolLabel) {
		t.Fatalf("stored pool runner = %+v, ok=%v", stored, ok)
	}
	if configured, online := f.e.CloudPoolStatus(); !configured || online != 1 {
		t.Fatalf("CloudPoolStatus after registration = (%v, %d), want (true, 1)", configured, online)
	}

	// Re-registering using bootstrap token keeps existing pool labels.
	t.Setenv("AGENTFLOW_RUNNER_BOOTSTRAP_TOKEN", "renew-boot")
	renewRec := requestWithHeaders(t, f.h, http.MethodPost, "/runners/register", map[string]any{
		"runnerId": registered.RunnerID, "name": "pool-worker-1", "version": domain.RunnerVersionConversationCLI,
	}, map[string]string{"X-Bootstrap-Token": "renew-boot"})
	if renewRec.Code != http.StatusOK {
		t.Fatalf("renew register failed: %d %s", renewRec.Code, renewRec.Body.String())
	}
	if renewed, ok := f.s.Runner(registered.RunnerID); !ok || !slices.Contains(renewed.Labels, domain.DefaultCloudPoolLabel) {
		t.Fatalf("renew dropped pool label: %+v", renewed)
	}

	// Member sees platformRunner without poolRunners; admin sees poolRunners & cloudPoolMode.
	memberDef := reqWith(member, http.MethodGet, "/api/runners/default", origin, "", http.StatusOK)
	var memberPayload map[string]any
	if err := json.Unmarshal(memberDef.Body.Bytes(), &memberPayload); err != nil {
		t.Fatal(err)
	}
	if _, exists := memberPayload["poolRunners"]; exists {
		t.Fatal("non-admin should not receive poolRunners list")
	}

	adminDef := reqWith(f.user, http.MethodGet, "/api/runners/default", origin, "", http.StatusOK)
	var adminPayload struct {
		PlatformRunner domain.PlatformRunnerStatus `json:"platformRunner"`
		PoolRunners    []repo.RunnerProjectView    `json:"poolRunners"`
	}
	if err := json.Unmarshal(adminDef.Body.Bytes(), &adminPayload); err != nil {
		t.Fatal(err)
	}
	if adminPayload.PlatformRunner.CloudPoolMode != domain.CloudPoolModePrefer || len(adminPayload.PoolRunners) != 1 || adminPayload.PoolRunners[0].ID != registered.RunnerID {
		t.Fatalf("admin /api/runners/default = %s", adminDef.Body.String())
	}

	// Toggle required and off modes.
	reqWith(f.user, http.MethodPut, "/api/runners/platform/cloud-pool", origin, `{"mode":"bad"}`, http.StatusBadRequest)
	reqWith(f.user, http.MethodPut, "/api/runners/platform/cloud-pool", origin, `{"mode":"required"}`, http.StatusOK)
	if pool := f.e.EffectiveCloudPool(); !pool.Required {
		t.Fatalf("expected required cloud pool, got %+v", pool)
	}
	reqWith(f.user, http.MethodPut, "/api/runners/platform/cloud-pool", origin, `{"mode":"off"}`, http.StatusOK)
	if configured, _ := f.e.CloudPoolStatus(); configured {
		t.Fatal("expected cloud pool to be off")
	}

	// Admin can rename pool runner; non-admin cannot.
	reqWith(member, http.MethodPut, "/api/runners/"+registered.RunnerID+"/name", origin, `{"name":"Hack"}`, http.StatusForbidden)
	reqWith(f.user, http.MethodPut, "/api/runners/"+registered.RunnerID+"/name", origin, `{"name":"Pool Alpha"}`, http.StatusOK)
	if got, _ := f.s.Runner(registered.RunnerID); got.Name != "Pool Alpha" {
		t.Fatalf("renamed pool runner = %q", got.Name)
	}

	// Removing online pool runner returns 409; non-admin 403; offline pool runner succeeds.
	reqWith(f.user, http.MethodDelete, "/api/runners/"+registered.RunnerID, origin, "", http.StatusConflict)
	if err := f.s.MarkRunnerOffline(registered.RunnerID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	reqWith(member, http.MethodDelete, "/api/runners/"+registered.RunnerID, origin, "", http.StatusForbidden)
	reqWith(f.user, http.MethodDelete, "/api/runners/"+registered.RunnerID, origin, "", http.StatusOK)
	if _, ok := f.s.Runner(registered.RunnerID); ok {
		t.Fatal("offline pool runner was not removed")
	}
}
