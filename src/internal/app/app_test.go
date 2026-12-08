package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func testApp(t *testing.T) *App {
	t.Helper()
	s, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		s.DB.Close()
	})
	a, err := New(s, "test")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func request(t *testing.T, h http.Handler, method, path string, payload any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(payload)
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewReader(b))
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAuthSetupCSRFAndRevision(t *testing.T) {
	a := testApp(t)
	h := a.Handler(http.NotFoundHandler())
	w := request(t, h, "GET", "/api/v1/settings", nil, nil, "")
	if w.Code != 401 {
		t.Fatal("settings not protected", w.Code)
	}
	w = request(t, h, "POST", "/api/v1/auth/setup", map[string]string{"password": "long-test-password", "server_name": "test", "token": "bad"}, nil, "")
	if w.Code != 403 {
		t.Fatal("setup token not enforced", w.Code)
	}
	w = request(t, h, "POST", "/api/v1/auth/setup", map[string]string{"password": "long-test-password", "server_name": "test", "token": a.BootToken}, nil, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	var auth map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &auth)
	cookie := cookies[0]
	w = request(t, h, "POST", "/api/v1/projects", map[string]string{"name": "project"}, cookie, "")
	if w.Code != 403 {
		t.Fatal("CSRF bypassed", w.Code)
	}
	w = request(t, h, "POST", "/api/v1/projects", model.Project{Name: "project"}, cookie, auth["csrf"])
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	settings := a.Settings()
	settings.ServerName = "new name"
	w = request(t, h, "PUT", "/api/v1/settings", settings, cookie, auth["csrf"])
	if w.Code != 200 {
		t.Fatal("setup left inconsistent revision", w.Code, w.Body.String())
	}
	w = request(t, h, "PUT", "/api/v1/settings", settings, cookie, auth["csrf"])
	if w.Code != 409 {
		t.Fatal("stale settings update accepted", w.Code)
	}
}

func TestNetworkFailureKeepsOneQueuedRunWithoutAttempt(t *testing.T) {
	a := testApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
	}))
	defer server.Close()
	v := model.Service{ID: store.ID(), ProjectID: "p", Name: "web", PackageType: "generic", ConnectionID: "c", Owner: "team", Package: "web", File: "dist.zip", Target: t.TempDir() + "/target", Automatic: true, Interval: 10, Revision: 1}
	c := model.Connection{ID: "c", URL: server.URL, Token: "token"}
	_ = a.Store.Put("service", v.ID, v.ProjectID, 0, v)
	r, err := a.enqueue(v, c, "v1", "", "automatic")
	if err != nil {
		t.Fatal(err)
	}
	r.Reload = []string{"nginx", "-s", "reload"}
	a.execute(context.Background(), r)
	var saved model.Run
	_ = a.Store.Get("run", r.ID, &saved)
	if saved.Status != "queued" || !saved.RetryAt.After(time.Now()) {
		t.Fatal("network failure did not back off", saved.Status, saved.Error)
	}
	var attempted int
	if err = a.Store.DB.QueryRow("SELECT attempted FROM attempts WHERE run=?", r.ID).Scan(&attempted); err != nil || attempted != 0 {
		t.Fatal("network failure consumed attempt", attempted, err)
	}

}

func TestErrorRedaction(t *testing.T) {
	r := model.Run{Connection: model.Connection{Token: "token-secret"}, Config: model.Service{Variables: []model.Variable{{Secret: true, Value: "env-secret"}}}}
	got := redact(r, "error token-secret env-secret")
	if got != "error [REDACTED] [REDACTED]" {
		t.Fatal(got)
	}
}
