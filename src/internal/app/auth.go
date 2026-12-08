package app

import (
	"net"
	"net/http"
	"time"

	"github.com/wifi504/easy-deploy/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func (a *App) login(w http.ResponseWriter, r *http.Request, password string) error {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	if until := a.loginFailures[host]; time.Now().Before(until) {
		return fail(429, "请稍后重试")
	}
	var saved string
	if a.Store.Get("auth", "admin", &saved) != nil || bcrypt.CompareHashAndPassword([]byte(saved), []byte(password)) != nil {
		a.loginFailures[host] = time.Now().Add(2 * time.Second)
		return fail(401, "密码错误")
	}
	delete(a.loginFailures, host)
	token, csrf := store.ID()+store.ID(), store.ID()
	_, err := a.Store.DB.Exec("INSERT INTO sessions(hash,csrf,expires) VALUES(?,?,?)", hash(token), csrf, time.Now().Add(24*time.Hour).Unix())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: "easy_deploy_session", Value: token, Path: "/", MaxAge: 86400, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
	send(w, 200, map[string]string{"user": "admin", "csrf": csrf})
	return nil
}
