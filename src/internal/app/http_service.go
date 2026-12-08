package app

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) services(w http.ResponseWriter, r *http.Request, id, action string) error {
	if r.Method == "GET" && action == "" {
		list, err := store.List[model.Service](a.Store, "service")
		if err != nil {
			return err
		}
		out := []model.Service{}
		for _, v := range list {
			if id == "" || v.ID == id {
				out = append(out, publicService(v))
			}
		}
		if id != "" {
			if len(out) == 0 {
				return store.ErrNotFound
			}
			send(w, 200, out[0])
		} else {
			send(w, 200, out)
		}
		return nil
	}
	if action != "" {
		var v model.Service
		if err := a.Store.Get("service", id, &v); err != nil {
			return err
		}
		var conn model.Connection
		if err := a.Store.Get("connection", v.ConnectionID, &conn); err != nil {
			return err
		}
		switch action {
		case "versions":
			list, err := a.Gitea.Versions(r.Context(), conn, v)
			if err != nil {
				return err
			}
			send(w, 200, list)
			return nil
		case "files":
			list, err := a.Gitea.Files(r.Context(), conn, v, r.URL.Query().Get("version"))
			if err != nil {
				return err
			}
			send(w, 200, list)
			return nil
		case "deploy":
			if r.Method != "POST" {
				return fail(405, "请用 POST")
			}
			var input struct {
				Version string `json:"version"`
			}
			if err := body(r, &input); err != nil {
				return err
			}
			if !validName.MatchString(input.Version) {
				return fail(400, "版本号格式错误")
			}
			if v.PackageType != "generic" {
				return fail(400, "容器部署已移除")
			}
			run, err := a.enqueue(v, conn, input.Version, "", "manual")
			if err != nil {
				return err
			}
			send(w, 202, publicRun(run))
			return nil
		case "acknowledge":
			if r.Method != "POST" {
				return fail(405, "请用 POST")
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			v.NeedsAttention = false
			if err := a.Store.Upsert("service", v.ID, v.ProjectID, v); err != nil {
				return err
			}
			send(w, 200, publicService(v))
			return nil

		}
		return fail(404, "操作不存在")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.maintenance {
		return fail(409, "维护中")
	}
	if r.Method == "DELETE" {
		var v model.Service
		if err := a.Store.Get("service", id, &v); err != nil {
			return err
		}
		if err := a.canDelete(v); err != nil {
			return err
		}
		if err := a.Store.DeleteService(id); err != nil {
			return err
		}
		a.Store.Cleanup()
		send(w, 200, map[string]bool{"ok": true})
		return nil
	}
	if r.Method != "POST" && r.Method != "PUT" {
		return fail(405, "方法不支持")
	}
	var v model.Service
	if err := body(r, &v); err != nil {
		return err
	}
	if strings.TrimSpace(v.Name) == "" || !validName.MatchString(v.Owner) || !validPackage(v.Package, v.PackageType) {
		return fail(400, "服务名、owner 和包名不能为空且格式需有效")
	}
	var project model.Project
	if a.Store.Get("project", v.ProjectID, &project) != nil {
		return fail(400, "项目不存在")
	}
	var conn model.Connection
	if a.Store.Get("connection", v.ConnectionID, &conn) != nil {
		return fail(400, "Gitea 连接不存在")
	}
	if v.Interval == 0 {
		v.Interval = 10
	}
	if v.Interval < 1 || v.Interval > 86400 {
		return fail(400, "检查周期需为 1–86400 秒")
	}
	if v.PackageType != "generic" && v.PackageType != "container" {
		return fail(400, "仅支持 generic/container")
	}
	if v.VersionRule == "" {
		v.VersionRule = "newest"
	}
	if v.VersionRule != "fixed" && v.VersionRule != "newest" {
		return fail(400, "版本规则不支持")
	}
	if v.VersionRule == "fixed" && v.Version == "" {
		return fail(400, "固定标签/版本不能为空")
	}
	if v.PackageType == "generic" {
		if v.StaticHealthURL != "" {
			healthURL, err := url.Parse(v.StaticHealthURL)
			if err != nil || healthURL.Host == "" || healthURL.User != nil || (healthURL.Scheme != "http" && healthURL.Scheme != "https") {
				return fail(400, "静态验证地址必须是无内嵌凭据的 HTTP(S) 地址")
			}
		}
		if v.StaticHealthFile != "" {
			file := filepath.Clean(v.StaticHealthFile)
			if filepath.IsAbs(file) || file == ".." || strings.HasPrefix(file, ".."+string(os.PathSeparator)) || strings.ContainsAny(file, "\\:") {
				return fail(400, "验证文件必须是部署目录内的相对路径，使用 / 分隔")
			}
		}
		if v.Target == "" || v.File == "" || filepath.Base(v.File) != v.File {
			return fail(400, "请填写绝对目标目录和制品文件名")
		}
	}
	if v.PackageType == "container" && v.Automatic {
		return fail(400, "容器包仅供目录查看，不支持自动部署")
	}

	revision := v.Revision
	if id == "" {
		id = store.ID()
		revision = 0
	} else {
		var old model.Service
		if err := a.Store.Get("service", id, &old); err != nil {
			return err
		}
		if old.Current != nil && old.PackageType != v.PackageType {
			return fail(409, "已有部署的服务不能更改部署类型，请新建服务")
		}
		v.Current = old.Current
		v.NeedsAttention = old.NeedsAttention
		for i := range v.Variables {
			if v.Variables[i].Secret && v.Variables[i].Value == "" {
				for _, o := range old.Variables {
					if o.Name == v.Variables[i].Name && o.Secret {
						v.Variables[i].Value = o.Value
					}
				}
			}
		}
	}
	v.ID = id
	v.Revision = revision + 1
	v.CheckError = ""
	v.NextCheck = time.Now().UTC().Add(time.Duration(v.Interval) * time.Second)
	for _, x := range v.Variables {
		if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(x.Name) {
			return fail(400, "变量名称无效")
		}
	}
	effective, err := expandService(v)
	if err != nil {
		return fail(400, err.Error())
	}
	if effective.PackageType == "generic" {
		effective.Target, err = a.staticTarget(effective.Target)
		if err != nil {
			return fail(400, err.Error())
		}
	}
	all, err := store.List[model.Service](a.Store, "service")
	if err != nil {
		return err
	}
	for _, other := range all {
		if other.ID == id {
			continue
		}
		if v.PackageType == "generic" && other.PackageType == "generic" {
			otherEffective, err := expandService(other)
			if err != nil {
				return fail(409, "已有静态服务的变量无法展开，请先修正配置")
			}
			otherTarget, err := canonicalPath(otherEffective.Target)
			if err != nil {
				return fail(409, "已有静态目标无法核对，请先修正路径")
			}
			if pathsOverlap(effective.Target, otherTarget) {
				return fail(409, "静态目标目录重复或相互包含")
			}
		}
	}
	if err := a.validateRunResources(v); err != nil {
		return fail(409, err.Error())
	}
	if err := a.Store.Put("service", id, v.ProjectID, revision, v); err != nil {
		return err
	}
	send(w, 200, publicService(v))
	return nil
}

func validPackage(name, kind string) bool {
	parts := strings.Split(name, "/")
	if kind != "container" && len(parts) != 1 {
		return false
	}
	for _, part := range parts {
		if !validName.MatchString(part) {
			return false
		}
	}
	return true
}
