package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestFirstUserAndSession(t *testing.T) {
	store, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	router := NewRouter(store)
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:5201")
		req.Host = "localhost:5201"
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	expect := func(res *httptest.ResponseRecorder, code int, body string) {
		t.Helper()
		if res.Code != code || !strings.Contains(res.Body.String(), body) {
			t.Fatalf("响应 = %d %q，期望 %d，包含 %q", res.Code, res.Body.String(), code, body)
		}
	}

	const base = "/api/v1/auth/"
	const credentials = `{"username":"test-admin","password":"test-password-for-setup"}`
	expect(call(http.MethodGet, "/healthz", "", nil), 204, "")
	expect(call(http.MethodGet, base+"status", "", nil), 200, `"setupRequired":true`)
	expect(call(http.MethodPost, base+"setup", credentials, nil), 201, "")
	expect(call(http.MethodPost, base+"setup", credentials, nil), 409, "")
	expect(call(http.MethodGet, base+"status", "", nil), 200, `"setupRequired":false,"user":null`)
	expect(call(http.MethodPost, base+"login", `{"username":"test-admin","password":"wrong"}`, nil), 401, "")
	login := call(http.MethodPost, base+"login", credentials, nil)
	expect(login, 200, `"username":"test-admin"`)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("登录会话 Cookie 缺失或属性不正确")
	}
	expect(call(http.MethodGet, base+"status", "", cookies[0]), 200, `"username":"test-admin"`)
	expect(call(http.MethodPost, base+"logout", "", cookies[0]), 204, "")
	expect(call(http.MethodGet, base+"status", "", cookies[0]), 200, `"user":null`)
}
