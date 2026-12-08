package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/deploy"
	"github.com/wifi504/easy-deploy/internal/model"
)

func (a *App) static(ctx context.Context, r *model.Run, prepared *bool) error {
	dir := filepath.Join(a.Store.Dir, "tmp", r.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	archive := filepath.Join(dir, filepath.Base(r.Config.File))
	f, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	err = a.Gitea.Download(ctx, r.Connection, r.Config, r.Version, structWriter{f, h})
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	actualDigest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if r.Digest != "" && r.Digest != actualDigest {
		return errors.New("历史制品内容已改变，拒绝将不同内容当作旧版本重新发布")
	}
	r.Digest = actualDigest
	files, err := a.Gitea.Files(ctx, r.Connection, r.Config, r.Version)
	if err != nil {
		return err
	}
	for _, file := range files {
		if file.Name == r.Config.File && file.SHA256 != "" && file.SHA256 != strings.TrimPrefix(r.Digest, "sha256:") {
			return errors.New("制品 SHA256 校验不匹配")
		}
	}
	target, err := a.staticTarget(r.Config.Target)
	if err != nil {
		return err
	}
	r.Config.Target = target
	next := target + ".easy-deploy-" + r.ID
	backup := target + ".easy-deploy-old-" + r.ID
	defer os.RemoveAll(next)
	if err = os.Mkdir(next, 0755); err != nil {
		return err
	}
	if err = deploy.Extract(archive, next); err != nil {
		return err
	}
	if r.Trigger == "automatic" {
		if err = a.Store.Attempt(r.ID); err != nil {
			return err
		}
	}
	*prepared = true
	a.reloadMu.Lock()
	defer a.reloadMu.Unlock()
	if err = a.phase(r, "deploying", "切换静态文件目录"); err != nil {
		return err
	}
	existed := false
	if _, e := os.Stat(target); e == nil {
		if e = os.Rename(target, backup); e != nil {
			return e
		}
		existed = true
	} else if !os.IsNotExist(e) {
		return e
	}
	if err = os.Rename(next, target); err != nil {
		if existed {
			_ = os.Rename(backup, target)
		}
		return err
	}
	_, err = a.runReload(ctx, r)
	if err == nil {
		err = a.phase(r, "verifying", "验证静态部署结果")
		if err == nil {
			err = verifyStatic(ctx, r.Config)
		}
	}
	if err != nil {
		a.log(r, "error", "reload 或静态验证失败，恢复旧目录："+err.Error())
		failed := target + ".easy-deploy-failed-" + r.ID
		if e := os.Rename(target, failed); e != nil {
			r.NeedsAttention = true
			a.block(r)
			return fmt.Errorf("reload 失败且恢复目录失败: %w", e)
		}
		defer os.RemoveAll(failed)
		if existed {
			if e := os.Rename(backup, target); e != nil {
				r.NeedsAttention = true
				a.block(r)
				return e
			}
			restoreCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if _, e := a.runReload(restoreCtx, r); e != nil {
				r.NeedsAttention = true
				a.block(r)
				return fmt.Errorf("旧文件已恢复，reload 再次失败: %w", e)
			}
			if r.Previous != nil {
				var previous model.Run
				if a.Store.Get("run", r.Previous.RunID, &previous) == nil {
					if e := verifyStatic(restoreCtx, previous.Config); e != nil {
						r.NeedsAttention = true
						a.block(r)
						return fmt.Errorf("旧文件已恢复，但验证失败: %w", e)
					}
				}
			}
		}
		return err
	}
	if err = a.commit(r, model.Snapshot{Version: r.Version, Digest: r.Digest, Revision: r.Config.Revision, RunID: r.ID, At: time.Now().UTC()}); err != nil {
		a.block(r)
		return err
	}
	_ = os.RemoveAll(backup)
	return nil
}

type writer interface{ Write([]byte) (int, error) }
type structWriter struct{ a, b writer }

func (w structWriter) Write(p []byte) (int, error) {
	n, e := w.a.Write(p)
	if e != nil {
		return n, e
	}
	_, e = w.b.Write(p[:n])
	return n, e
}
func (a *App) runReload(ctx context.Context, r *model.Run) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result, err := a.Runner.Run(ctx, r.Reload, nil, "", nil)
	a.log(r, "info", result.Output)
	if err != nil {
		return result.Output, fmt.Errorf("Nginx reload 失败，退出码 %d: %w", result.ExitCode, err)
	}
	return result.Output, nil
}
