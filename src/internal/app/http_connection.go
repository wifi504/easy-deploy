package app

import (
	"net/http"
	"strconv"

	"github.com/wifi504/easy-deploy/internal/artifact"
	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) connections(w http.ResponseWriter, r *http.Request, id, action string) error {
	if action != "" {
		var c model.Connection
		if err := a.Store.Get("connection", id, &c); err != nil {
			return err
		}
		if action == "test" {
			u, err := a.Gitea.Identity(r.Context(), c)
			if err != nil {
				a.Store.Log("connection", id, "", "error", "test", err.Error())
				return err
			}
			send(w, 200, u)
			return nil
		}
		if action == "packages" {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			list, err := a.Gitea.Packages(r.Context(), c, r.URL.Query().Get("owner"), r.URL.Query().Get("type"), r.URL.Query().Get("q"), page)
			if err != nil {
				return err
			}
			send(w, 200, list)
			return nil
		}
		if action == "versions" || action == "files" {
			if r.Method != "GET" {
				return fail(405, "读取制品需要 GET")
			}
			query := r.URL.Query()
			service := model.Service{
				Owner: query.Get("owner"), PackageType: query.Get("type"), Package: query.Get("package"),
			}
			if service.Owner == "" || service.Package == "" || (service.PackageType != "generic" && service.PackageType != "container") {
				return fail(400, "请选择有效的 Package")
			}
			if action == "versions" {
				versions, err := a.Gitea.Versions(r.Context(), c, service)
				if err != nil {
					return err
				}
				send(w, 200, versions)
				return nil
			}
			if query.Get("version") == "" {
				return fail(400, "请选择制品版本")
			}
			files, err := a.Gitea.Files(r.Context(), c, service, query.Get("version"))
			if err != nil {
				return err
			}
			send(w, 200, files)
			return nil
		}
		if action == "owners" {
			var owners []map[string]any
			err := a.Gitea.Get(r.Context(), c, "/api/v1/user/orgs?limit=50", &owners)
			if err != nil {
				return err
			}
			send(w, 200, map[string]any{"username": c.Username, "organizations": owners})
			return nil
		}
		return fail(404, "操作不存在")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == "GET" {
		list, err := store.List[model.Connection](a.Store, "connection")
		if err != nil {
			return err
		}
		for i := range list {
			list[i].HasToken = list[i].Token != ""
			list[i].Token = ""
		}
		send(w, 200, list)
		return nil
	}
	if a.maintenance {
		return fail(409, "维护中")
	}
	if r.Method == "DELETE" {
		services, _ := store.List[model.Service](a.Store, "service")
		for _, s := range services {
			if s.ConnectionID == id {
				return fail(409, "连接仍被服务引用")
			}
		}
		workflows, err := store.List[model.Workflow](a.Store, "workflow")
		if err != nil {
			return err
		}
		for _, workflow := range workflows {
			if workflow.ConnectionID == id {
				return fail(409, "连接仍被工作流订阅引用")
			}
		}
		_, err = a.Store.DB.Exec("DELETE FROM objects WHERE kind='connection' AND id=?", id)
		send(w, 200, map[string]bool{"ok": true})
		return err
	}
	if r.Method != "POST" && r.Method != "PUT" {
		return fail(405, "保存连接需要 POST 或 PUT")
	}
	var c model.Connection
	if err := body(r, &c); err != nil {
		return err
	}
	base, err := artifact.Base(c.URL)
	if err != nil {
		return fail(400, err.Error())
	}
	c.URL = base
	rev := c.Revision
	if id == "" {
		id = store.ID()
		rev = 0
	} else {
		var old model.Connection
		if err = a.Store.Get("connection", id, &old); err != nil {
			return err
		}
		if c.Token == "" {
			c.Token = old.Token
		}
	}
	if c.Name == "" || c.Token == "" {
		return fail(400, "连接名和 Token 不能为空")
	}
	c.ID = id
	c.Revision = rev + 1
	u, err := a.Gitea.Identity(r.Context(), c)
	if err != nil {
		return err
	}
	c.Username, _ = u["login"].(string)
	if err = a.Store.Put("connection", id, "", rev, c); err != nil {
		return err
	}
	c.HasToken = true
	c.Token = ""
	send(w, 200, c)
	return nil
}
