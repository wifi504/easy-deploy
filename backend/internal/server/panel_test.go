package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestPanelUserLifecycle(t *testing.T) {
	ctx := t.Context()
	store, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	code, err := store.IssueAdminCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const password = "test-password-for-panel"
	if err := store.Setup(ctx, code, "first-user", password); err != nil {
		t.Fatal(err)
	}
	_, token, err := store.Login(ctx, "first-user", password)
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(store, nil, nil, nil)
	call := func(method, path, body, session string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "https://example.test/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if session != "" {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: session})
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s 返回 %d，预期 %d：%s", method, path, res.Code, want, res.Body)
		}
		return res.Body.Bytes()
	}
	call(http.MethodGet, "panel/users", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "panel/users?page=0", "", token, http.StatusBadRequest)
	call(http.MethodGet, "ssh/users?page=0", "", token, http.StatusBadRequest)
	call(http.MethodGet, "panel/audit?page=0", "", token, http.StatusBadRequest)
	call(http.MethodGet, "panel/users?pageSize=25", "", token, http.StatusBadRequest)
	call(http.MethodGet, "ssh/users?pageSize=101", "", token, http.StatusBadRequest)
	call(http.MethodGet, "panel/audit?pageSize=0", "", token, http.StatusBadRequest)
	call(http.MethodPatch, "panel/users/1", `{"enabled":false}`, token, http.StatusConflict)
	call(http.MethodDelete, "panel/users/1", "", token, http.StatusConflict)
	call(http.MethodPost, "panel/users", `{"username":"second-user","password":"`+password+`"}`, token, http.StatusCreated)
	_, secondToken, err := store.Login(ctx, "second-user", password)
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodGet, "ssh/status", "", secondToken, http.StatusOK)
	call(http.MethodPatch, "panel/users/2", `{"username":"renamed-user","enabled":false}`, token, http.StatusNoContent)
	call(http.MethodGet, "panel/audit", "", secondToken, http.StatusUnauthorized)
	if _, _, err := store.Login(ctx, "renamed-user", password); err != auth.ErrCredentials {
		t.Fatalf("停用用户仍可登录：%v", err)
	}
	const newPassword = "new-recovery-test-password"
	if err := store.RecoverPanelUser(ctx, "renamed-user", newPassword); err != nil {
		t.Fatal(err)
	}
	_, recoveredToken, err := store.Login(ctx, "renamed-user", newPassword)
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodDelete, "panel/users/2", "", token, http.StatusNoContent)
	call(http.MethodGet, "panel/users", "", recoveredToken, http.StatusUnauthorized)
	var audit struct {
		Items    []auth.AuditEvent
		Page     int
		PageSize int
		HasNext  bool
	}
	if err := json.Unmarshal(call(http.MethodGet, "panel/audit", "", token, http.StatusOK), &audit); err != nil {
		t.Fatal(err)
	}
	if audit.Page != 1 || audit.PageSize != 10 || audit.HasNext || len(audit.Items) != 5 || audit.Items[0].Action != "delete" || audit.Items[0].TargetUsername != "renamed-user" ||
		audit.Items[1].Action != "recover" || audit.Items[1].ActorUsername != "Linux root" {
		t.Fatalf("审计事件不完整：%+v", audit.Items)
	}
	if err := json.Unmarshal(call(http.MethodGet, "panel/audit?page=2&pageSize=50", "", token, http.StatusOK), &audit); err != nil {
		t.Fatal(err)
	}
	if audit.Page != 2 || audit.PageSize != 50 || audit.HasNext || audit.Items == nil || len(audit.Items) != 0 {
		t.Fatalf("超出数据范围的页应返回空列表：%+v", audit)
	}
}
