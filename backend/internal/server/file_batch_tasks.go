package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wifi504/easy-deploy/backend/internal/fileops"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const fileBatchTaskKind = "file-batch"

type fileBatchInput struct {
	Action      string             `json:"action"`
	Recursive   bool               `json:"recursive,omitempty"`
	Destination string             `json:"destination"`
	Entries     []fileBatchItem    `json:"entries"`
	Strategy    fileops.Strategy   `json:"strategy"`
	Conflicts   []fileops.Conflict `json:"conflicts"`
}

type fileBatchItem struct {
	Path string `json:"path"`
	Mode string `json:"mode,omitempty"`
}

func (input fileBatchInput) validate() (string, error) {
	if len(input.Entries) == 0 || len(input.Entries) > 1000 {
		return "", fs.ErrInvalid
	}
	title := map[string]string{"paste": "粘贴", "move": "移动", "delete": "删除"}[input.Action]
	if title == "" {
		return "", fs.ErrInvalid
	}
	if input.Action != "delete" {
		if _, err := managedPath(input.Destination); err != nil {
			return "", err
		}
	}
	for _, entry := range input.Entries {
		name, err := managedPath(entry.Path)
		if err != nil {
			return "", err
		}
		if name == "." || (input.Action == "paste" && entry.Mode != "copy" && entry.Mode != "cut") {
			return "", fs.ErrInvalid
		}
	}
	return title, checkConflictStrategy(input.Strategy)
}

func enqueueFileBatchTask(store *auth.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input fileBatchInput
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		title, err := input.validate()
		if err != nil {
			writeFileError(c, err)
			return
		}
		if input.Action != "delete" && (c.Query("check") == "true" || input.Strategy != "") {
			root, err := os.OpenRoot(string(filepath.Separator))
			if err != nil {
				writeFileError(c, err)
				return
			}
			defer root.Close()
			conflicts, err := checkBatchTarget(c.Request.Context(), managedConflictFiles(root), input)
			if err != nil {
				writeFileError(c, err)
				return
			}
			if c.Query("check") == "true" {
				c.JSON(http.StatusOK, gin.H{"conflicts": conflicts})
				return
			}
			if input.Strategy == fileops.Overwrite && !fileops.SameConflicts(input.Conflicts, conflicts) {
				writeFileError(c, fs.ErrExist)
				return
			}
		}
		audit, ok := beginHostAudit(c, store, auth.AuditFiles, input.Destination, "file-batch-"+input.Action, "提交批量"+title+"任务")
		if !ok {
			return
		}
		defer audit()
		payload, _ := json.Marshal(input)
		actor := c.MustGet("panelUser").(*auth.User)
		id, err := store.EnqueueTask(c.Request.Context(), actor.ID, fileBatchTaskKind, fmt.Sprintf("批量%s %d 项", title, len(input.Entries)), string(payload))
		if err != nil {
			authError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"id": id})
	}
}

func fileBatchTaskHandler(base string) auth.TaskHandler {
	return func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var input fileBatchInput
		if err := json.Unmarshal([]byte(task.Input), &input); err != nil {
			return "无法读取批量文件任务参数", err
		}
		title, err := input.validate()
		if err != nil {
			return "批量文件任务参数无效", err
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return "无法打开文件管理根目录", err
		}
		defer root.Close()
		var output strings.Builder
		var failures error
		files := managedConflictFiles(root)
		approved := fileops.Approvals(input.Conflicts)
		for _, entry := range input.Entries {
			if err := ctx.Err(); err != nil {
				return output.String(), err
			}
			name, _ := managedPath(entry.Path)
			fmt.Fprintf(&output, "正在%s %q\n", title, entry.Path)
			auth.ReportTaskOutput(ctx, output.String())
			var err error
			if input.Strategy != "" && input.Action != "delete" {
				var skipped []string
				target := path.Join(input.Destination, path.Base(entry.Path))
				_, err = fileops.Apply(ctx, files, path.Clean(entry.Path), target, input.Strategy, approved, input.Action == "move" || entry.Mode == "cut", &skipped)
				for _, item := range skipped {
					fmt.Fprintf(&output, "已跳过 %q\n", item)
				}
				if err == nil && len(skipped) != 0 {
					auth.ReportTaskOutput(ctx, output.String())
					continue
				}
			} else {
				switch input.Action {
				case "paste":
					err = pasteManagedEntry(ctx, root, name, input.Destination, entry.Mode == "copy")
				case "move":
					err = relocateManagedFile(root, name, path.Join(input.Destination, filepath.Base(name)), false)
				case "delete":
					err = removeManagedEntry(root, name)
				}
			}
			if err != nil {
				fmt.Fprintf(&output, "%s失败 %q：%v\n", title, entry.Path, err)
				failures = errors.Join(failures, err)
			} else {
				fmt.Fprintf(&output, "%s成功 %q\n", title, entry.Path)
			}
			auth.ReportTaskOutput(ctx, output.String())
		}
		return output.String(), failures
	}
}
