package app

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) projects(w http.ResponseWriter, r *http.Request, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == "GET" {
		list, err := store.List[model.Project](a.Store, "project")
		if err != nil {
			return err
		}
		send(w, 200, list)
		return nil
	}
	if a.maintenance {
		return fail(409, "维护中")
	}
	if r.Method == "DELETE" {
		services, _ := store.List[model.Service](a.Store, "service")
		for _, v := range services {
			if v.ProjectID == id {
				if err := a.canDelete(v); err != nil {
					return err
				}
			}
		}
		for _, v := range services {
			if v.ProjectID == id {
				if err := a.Store.DeleteService(v.ID); err != nil {
					return err
				}
			}
		}
		_, err := a.Store.DB.Exec("DELETE FROM objects WHERE kind='project' AND id=?", id)
		a.Store.Cleanup()
		send(w, 200, map[string]bool{"ok": true})
		return err
	}
	if r.Method != "POST" && r.Method != "PUT" {
		return fail(405, "方法不支持")
	}
	var v model.Project
	if err := body(r, &v); err != nil {
		return err
	}
	if strings.TrimSpace(v.Name) == "" {
		return fail(400, "项目名称不能为空")
	}
	revision := v.Revision
	if id == "" {
		id = store.ID()
		revision = 0
	}
	v.ID = id
	v.Revision = revision + 1
	if err := a.Store.Put("project", id, "", revision, v); err != nil {
		return err
	}
	send(w, 200, v)
	return nil
}
func (a *App) canDelete(v model.Service) error {
	if a.checking[v.ID] || a.activeService(v.ID) {
		return fail(409, "服务正在检查或部署，请等待结束后再删除")
	}
	return nil
}

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]*$`)
