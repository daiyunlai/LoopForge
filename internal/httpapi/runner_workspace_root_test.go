// Author: DaiYunLai
// Created: 2026-12-10 22:05:00 +08:00
// Description: 校验执行机器工作区根目录设置的权限控制与跨平台路径合法性。

package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

func TestRunnerWorkspaceRootSettingsOnlyForOwner(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	const onlineID = "owns-workspace-root"
	for _, runner := range []domain.Runner{
		{ID: onlineID, OwnerUserID: f.user.ID, RunnerVersion: domain.RunnerVersionWorkspaceRootSettings, Status: domain.RunnerStatusOnline},
		{ID: "old-runner", OwnerUserID: f.user.ID, RunnerVersion: domain.RunnerVersionPrivilegedSandbox, Status: domain.RunnerStatusOnline},
		{ID: "offline-runner", OwnerUserID: f.user.ID, RunnerVersion: domain.RunnerVersionWorkspaceRootSettings, Status: domain.RunnerStatusOffline},
	} {
		if err := f.s.PutRunner(runner); err != nil {
			t.Fatal(err)
		}
	}
	hub := newRunnerControlHub()
	conn := &runnerControlConn{runnerID: onlineID, ownerUserID: f.user.ID, send: make(chan runnerControlMessage, 1), done: make(chan struct{})}
	hub.conns[onlineID] = conn
	h := &runnersHandlers{deps: &deps{repo: f.s}, runnerControls: hub}
	done := make(chan struct{})
	go func() {
		defer close(done)
		path := "/Volumes/Old workspace"
		for message := range conn.send {
			request := message.WorkspaceRequest
			if request.Operation != domain.RunnerWorkspaceOperationRootSettings {
				t.Errorf("unexpected operation %q", request.Operation)
			}
			if request.WorkspaceRootOwnerID != 0 {
				t.Error("owner check was forwarded to the Runner")
			}
			if settings := request.WorkspaceRootSettings; settings != nil {
				path = settings.Path
			}
			payload, _ := json.Marshal(domain.RunnerWorkspaceRootSettings{Path: path})
			hub.resolveWorkspace(conn, message.RequestID, domain.RunnerWorkspaceResponse{Status: http.StatusOK, Payload: payload})
		}
	}()
	t.Cleanup(func() { close(conn.send); <-done })
	router := gin.New()
	router.GET("/api/runners/:id/workspace-root", h.runnerWorkspaceRoot)
	router.PUT("/api/runners/:id/workspace-root", h.runnerWorkspaceRoot)
	other := domain.User{ID: f.user.ID + 1, LoginName: "another-member"}
	for _, tc := range []struct {
		runner, method string
		user           domain.User
		status         int
		path           string
	}{
		{onlineID, http.MethodGet, other, http.StatusForbidden, ""},
		{onlineID, http.MethodPut, other, http.StatusForbidden, ""},
		{onlineID, http.MethodGet, f.user, http.StatusOK, "/Volumes/Old workspace"},
		{onlineID, http.MethodPut, f.user, http.StatusOK, "/Volumes/New workspace"},
		{"old-runner", http.MethodGet, f.user, http.StatusConflict, ""},
		{"offline-runner", http.MethodGet, f.user, http.StatusServiceUnavailable, ""},
	} {
		req := httptest.NewRequest(tc.method, "/api/runners/"+tc.runner+"/workspace-root", strings.NewReader(`{"path":"/Volumes/New workspace"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, authedRequest(t, req, tc.user))
		if rec.Code != tc.status {
			t.Fatalf("%s %s: got %d, want %d: %s", tc.method, tc.runner, rec.Code, tc.status, rec.Body)
		}
		var settings domain.RunnerWorkspaceRootSettings
		if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil || settings.Path != tc.path {
			t.Fatalf("%s %s: path %q, want %q: %s", tc.method, tc.runner, settings.Path, tc.path, rec.Body)
		}
	}
}

func TestRunnerWorkspaceRootAcceptsWindowsPaths(t *testing.T) {
	f := cvBNewHTTPFixture(t)
	const winID = "win-runner-root"
	if err := f.s.PutRunner(domain.Runner{
		ID:            winID,
		OS:            "windows",
		OwnerUserID:   f.user.ID,
		RunnerVersion: domain.RunnerVersionWorkspaceRootSettings,
		Status:        domain.RunnerStatusOnline,
	}); err != nil {
		t.Fatal(err)
	}
	hub := newRunnerControlHub()
	conn := &runnerControlConn{runnerID: winID, ownerUserID: f.user.ID, send: make(chan runnerControlMessage, 1), done: make(chan struct{})}
	hub.conns[winID] = conn
	h := &runnersHandlers{deps: &deps{repo: f.s}, runnerControls: hub}
	done := make(chan struct{})
	go func() {
		defer close(done)
		current := `C:\Users\dev\.agentflow-runner\workspace`
		for message := range conn.send {
			if settings := message.WorkspaceRequest.WorkspaceRootSettings; settings != nil {
				current = settings.Path
			}
			payload, _ := json.Marshal(domain.RunnerWorkspaceRootSettings{Path: current})
			hub.resolveWorkspace(conn, message.RequestID, domain.RunnerWorkspaceResponse{Status: http.StatusOK, Payload: payload})
		}
	}()
	t.Cleanup(func() { close(conn.send); <-done })
	router := gin.New()
	router.GET("/api/runners/:id/workspace-root", h.runnerWorkspaceRoot)
	router.PUT("/api/runners/:id/workspace-root", h.runnerWorkspaceRoot)

	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, authedRequest(t, httptest.NewRequest(http.MethodGet, "/api/runners/"+winID+"/workspace-root", nil), f.user))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET windows workspace root: status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	putRec := httptest.NewRecorder()
	router.ServeHTTP(putRec, authedRequest(t, httptest.NewRequest(http.MethodPut, "/api/runners/"+winID+"/workspace-root", strings.NewReader(`{"path":"D:\\LoopForge\\workspaces"}`)), f.user))
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT windows workspace root: status=%d body=%s", putRec.Code, putRec.Body.String())
	}
}
