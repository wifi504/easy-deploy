package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestHostAdminNeedsTLSAndUsesCodeOnce(t *testing.T) {
	store, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	code, err := store.IssueAdminCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(store, nil, nil, nil)
	payload := `{"username":"local-admin","password":"local-only-test-password","code":"` + code + `"}`
	call := func(address, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, address, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	if res := call("http://example.test/api/v1/auth/setup", payload, nil); res.Code != http.StatusUpgradeRequired {
		t.Fatalf("明文初始化返回 %d", res.Code)
	}
	if res := call("https://example.test/api/v1/auth/setup", payload, nil); res.Code != http.StatusCreated {
		t.Fatalf("初始化返回 %d：%s", res.Code, res.Body)
	}
	if res := call("https://example.test/api/v1/auth/setup", payload, nil); res.Code != http.StatusForbidden {
		t.Fatalf("重复初始化返回 %d", res.Code)
	}
	if _, err := store.IssueAdminCode(t.Context()); err != auth.ErrInitialized {
		t.Fatalf("已有管理员时重新签发初始化码：%v", err)
	}
	login := call("https://example.test/api/v1/auth/login", payload, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("登录返回 %d：%s", login.Code, login.Body)
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure {
		t.Fatal("管理会话必须通过安全 Cookie 传输")
	}
	req := httptest.NewRequest(http.MethodGet, "https://example.test/api/v1/ssh/status", nil)
	req.AddCookie(cookies[0])
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"ssh":`) {
		t.Fatalf("管理员状态返回 %d：%s", res.Code, res.Body)
	}
	policyURL := "https://example.test/api/v1/ssh/policy/rollback"
	if res := call(policyURL, `{}`, nil); res.Code != http.StatusUnauthorized {
		t.Fatalf("匿名 SSH 操作返回 %d", res.Code)
	}
	if res := call(policyURL, `{}`, cookies[0]); res.Code != http.StatusServiceUnavailable {
		t.Fatalf("已授权操作应直接执行至服务检查，实际返回 %d", res.Code)
	}
	if res := call("https://example.test/api/v1/ssh/users/root/delete", `{"nameConfirmation":"root","uid":0,"home":"/root"}`, cookies[0]); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("管理员也不能删除 root，实际返回 %d", res.Code)
	}
	if res := call("https://example.test/api/v1/ssh/users/root/sudo", `{"uid":0,"enabled":false}`, cookies[0]); res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("管理员也不能关闭 root 的 sudo，实际返回 %d", res.Code)
	}
	const password = "never-store-this-system-password"
	res = call("https://example.test/api/v1/ssh/users/invalid%20user/password", `{"systemPassword":"`+password+`"}`, cookies[0])
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("无效系统用户的密码变更返回 %d", res.Code)
	}
	events, err := store.PanelAudit(t.Context(), 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 4 || events[0].Action != "system-password" || events[0].ActorUsername != "local-admin" ||
		events[0].TargetUsername != "invalid user" || events[0].Detail != "设置系统密码（未成功）" {
		t.Fatalf("SSH 写操作未按预期审计：%+v", events)
	}
	if res := call("https://example.test/api/v1/auth/logout", "", cookies[0]); res.Code != http.StatusNoContent {
		t.Fatalf("退出返回 %d", res.Code)
	}
	afterLogout := httptest.NewRecorder()
	router.ServeHTTP(afterLogout, req)
	if afterLogout.Code != http.StatusUnauthorized {
		t.Fatalf("已退出会话仍能访问 SSH 管理：%d", afterLogout.Code)
	}

}
