package server

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const (
	dockerFileLimit = 8 << 20
)

var dockerFileID = regexp.MustCompile("^[0-9a-f]{12,64}$")
var dockerArchiveClient = &http.Client{Transport: &http.Transport{
	DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", dockerEngineSocket)
	},
}}

type dockerFileStat struct {
	Name       string      `json:"name"`
	Size       int64       `json:"size"`
	Mode       os.FileMode `json:"mode"`
	Mtime      time.Time   `json:"mtime"`
	LinkTarget string      `json:"linkTarget"`
}

func dockerPath(raw string) (string, error) {
	if !strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, "\x00\r\n") || len(raw) > 4096 {
		return "", errors.New("请输入有效的绝对路径")
	}
	return path.Clean(raw), nil
}

func dockerArchive(ctx context.Context, method, id, location string, body io.Reader) (*http.Response, error) {
	endpoint := "http://docker/containers/" + id + "/archive?" + url.Values{"path": {location}}.Encode()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-tar")
	}
	resp, err := dockerArchiveClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, os.ErrNotExist
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		var message struct{ Message string }
		_ = json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&message)
		if message.Message == "" {
			message.Message = resp.Status
		}
		return nil, errors.New(message.Message)
	}
	return resp, nil
}

func containerFileStat(ctx context.Context, id, location string) (dockerFileStat, error) {
	var item dockerFileStat
	resp, err := dockerArchive(ctx, http.MethodHead, id, location, nil)
	if err != nil {
		return item, err
	}
	defer resp.Body.Close()
	data, err := base64.StdEncoding.DecodeString(resp.Header.Get("X-Docker-Container-Path-Stat"))
	if err != nil {
		return item, err
	}
	err = json.Unmarshal(data, &item)
	return item, err
}

func dockerContainerRunning(ctx context.Context, id string) (bool, error) {
	out, err := localDocker(ctx, "inspect", "--type", "container", "--format", "{{.State.Running}} {{.State.Paused}}", id).Output()
	return strings.TrimSpace(string(out)) == "true false", err
}

var errDockerContainerNotRunning = errors.New("文件操作仅支持运行中的容器")

func requireRunningDockerContainer(ctx context.Context, id string) error {
	running, err := dockerContainerRunning(ctx, id)
	if err != nil {
		return err
	}
	if !running {
		return errDockerContainerNotRunning
	}
	return nil
}

type dockerBrowserEntry struct {
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Size       int64     `json:"size"`
	Modified   time.Time `json:"modified"`
	LinkTarget string    `json:"linkTarget,omitempty"`
}

func readDockerFileArchive(ctx context.Context, id, location string) ([]byte, *tar.Header, error) {
	resp, err := dockerArchive(ctx, http.MethodGet, id, location, nil)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	reader := tar.NewReader(resp.Body)
	header, err := reader.Next()
	if err != nil {
		return nil, nil, err
	}
	if !header.FileInfo().Mode().IsRegular() || header.Size > dockerFileLimit {
		return nil, nil, errors.New("文件类型或大小已变化")
	}
	data, err := io.ReadAll(reader)
	return data, header, err
}

func writeDockerEntry(ctx context.Context, id, location string, header tar.Header, data []byte) error {
	var buf bytes.Buffer
	writer := tar.NewWriter(&buf)
	header.Name = path.Base(location)
	header.Size = int64(len(data))
	header.ModTime = time.Now().Truncate(time.Second)
	if err := writer.WriteHeader(&header); err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	resp, err := dockerArchive(ctx, http.MethodPut, id, path.Dir(location), &buf)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func dockerFileVersion(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func dockerFileChange(ctx context.Context, id, location string, input dockerFileChangeInput) (string, error) {
	if location == "/" {
		return "", errors.New("不能修改容器根目录")
	}
	switch input.Action {
	case "save":
		if len(input.Text) > dockerFileLimit {
			return "", errors.New("文件超过 8 MiB")
		}
		version := input.Version
		if input.ForceWrite {
			version = "*"
		}
		data := []byte(input.Text)
		_, err := containerToolCommand(ctx, id, data, "save", location, version)
		return dockerFileVersion(data), err
	case "create", "mkdir", "delete":
		_, err := containerToolExec(ctx, id, input.Action, location)
		return "", err
	case "rename":
		destination, err := dockerPath(input.Destination)
		if err != nil {
			return "", err
		}
		_, err = containerToolExec(ctx, id, "rename", location, destination)
		return "", err
	default:
		return "", errors.New("不支持此文件操作")
	}
}

var errDockerFileChanged = errors.New("目标已存在或文件已被修改")

type dockerFileChangeInput struct {
	Action      string `json:"action"`
	Text        string `json:"text"`
	Version     string `json:"version"`
	Destination string `json:"destination"`
	ForceWrite  bool   `json:"forceWrite"`
}

func fileDockerError(c *gin.Context, err error) {
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, os.ErrNotExist):
		status = http.StatusNotFound
	case errors.Is(err, os.ErrExist), errors.Is(err, errDockerFileChanged):
		c.Header("X-File-Conflict", "true")
		status = http.StatusConflict
	case errors.Is(err, errDockerContainerNotRunning):
		status = http.StatusConflict
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	}
	c.JSON(status, gin.H{"error": err.Error()})
}

func dockerFiles(group *gin.RouterGroup, store *auth.Store) {
	group.Any("/containers/:id/files/:operation", func(c *gin.Context) {
		id := c.Param("id")
		if !dockerFileID.MatchString(id) {
			fileDockerError(c, errors.New("容器 ID 无效"))
			return
		}
		operation := c.Param("operation")
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		if c.Request.Method == http.MethodPost && operation == "extract" {
			queueContainerExtraction(c, ctx, store, id)
			return
		}
		lock := containerFilesLock(id)
		switch {
		case operation == "inject" || operation == "remove":
			if !lock.TryLock() {
				c.JSON(http.StatusConflict, gin.H{"error": "容器文件操作正在执行，请稍后重试"})
				return
			}
			defer lock.Unlock()
		default:
			lock.Lock()
			defer lock.Unlock()
		}
		if err := ctx.Err(); err != nil {
			fileDockerError(c, err)
			return
		}
		switch {
		case operation == "tool" && c.Request.Method == http.MethodGet,
			(operation == "inject" || operation == "remove") && c.Request.Method == http.MethodPost:
			if operation != "tool" {
				audit, ok := beginHostAudit(c, store, auth.AuditDocker, id, "container-file-tool-"+operation, "容器管理工具")
				if !ok {
					return
				}
				defer audit()
			}
			state, err := checkContainerTool(ctx, id, operation)
			if err != nil {
				fileDockerError(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"state": state, "path": containerToolPath, "minimumMemoryMiB": containerToolMinMemory >> 20})
			return
		}
		if err := ensureVerifiedContainerTool(ctx, id); err != nil {
			fileDockerError(c, err)
			return
		}
		ctx, recheck := trackContainerToolFailure(ctx, id)
		defer recheck()
		if c.Request.Method == http.MethodPost && (operation == "transfer-check" || operation == "transfer") {
			dockerTransferRequest(c, ctx, store, id, operation == "transfer")
			return
		}
		if c.Request.Method == http.MethodPost && operation == "batch-tasks" {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
			var input fileBatchInput
			if c.ShouldBindJSON(&input) != nil || len(input.Entries) == 0 || len(input.Entries) > 100 {
				fileDockerError(c, errors.New("文件操作参数无效"))
				return
			}
			if err := checkConflictStrategy(input.Strategy); err != nil {
				fileDockerError(c, err)
				return
			}
			if input.Action != "delete" {
				if input.Action != "paste" && input.Action != "move" {
					fileDockerError(c, os.ErrInvalid)
					return
				}
				dest, err := dockerPath(input.Destination)
				if err != nil {
					fileDockerError(c, err)
					return
				}
				input.Destination = dest
				data, err := json.Marshal(input)
				if err != nil {
					fileDockerError(c, err)
					return
				}
				command, field := "batch-check", "conflicts"
				if c.Query("check") != "true" {
					if input.Strategy == "" {
						fileDockerError(c, errDockerFileChanged)
						return
					}
					audit, ok := beginHostAudit(c, store, auth.AuditDocker, id, "container-file-batch-"+input.Action, "批量变更容器文件")
					if !ok {
						return
					}
					defer audit()
					command, field = "batch-apply", "skipped"
				}
				out, err := containerToolCommand(ctx, id, data, command, dest)
				if err != nil {
					fileDockerError(c, err)
					return
				}
				if !json.Valid(out) {
					fileDockerError(c, errors.New("容器工具返回了无效的批量结果"))
					return
				}
				c.JSON(http.StatusOK, gin.H{field: json.RawMessage(out)})
				return
			}
			audit, ok := beginHostAudit(c, store, auth.AuditDocker, id, "container-file-batch-delete", "批量删除容器文件")
			if !ok {
				return
			}
			defer audit()
			data, err := json.Marshal(input)
			if err != nil {
				fileDockerError(c, err)
				return
			}
			if _, err := containerToolCommand(ctx, id, data, "batch-delete", "/"); err != nil {
				fileDockerError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
		location, err := dockerPath(c.Query("path"))
		if err != nil {
			fileDockerError(c, err)
			return
		}
		if c.Request.Method == http.MethodPost && operation == "change" {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6*dockerFileLimit+1024)
			var input dockerFileChangeInput
			if c.ShouldBindJSON(&input) != nil {
				fileDockerError(c, errors.New("文件操作参数无效"))
				return
			}
			if location == "/" {
				fileDockerError(c, errors.New("不能修改容器根目录"))
				return
			}
			audit, ok := beginHostAudit(c, store, auth.AuditDocker, id, "container-file-change", "变更容器文件")
			if !ok {
				return
			}
			defer audit()
			version, err := dockerFileChange(ctx, id, location, input)
			if err != nil {
				fileDockerError(c, err)
				return
			}
			if version != "" {
				c.Header("X-File-Version", version)
			}
			c.Status(http.StatusNoContent)
			return
		}
		if c.Request.Method != http.MethodGet {
			c.Status(http.StatusMethodNotAllowed)
			return
		}
		switch operation {
		case "list":
			page, size, offset, ok := managementPage(c)
			if !ok {
				return
			}
			entries := make([]dockerBrowserEntry, 0)
			if err := containerToolJSON(ctx, id, &entries, "list", location); err != nil {
				fileDockerError(c, err)
				return
			}
			if c.Query("directoriesOnly") == "true" {
				filtered := entries[:0]
				for _, e := range entries {
					if e.Kind == "directory" {
						filtered = append(filtered, e)
					}
				}
				entries = filtered
			}
			sort.Slice(entries, func(i, j int) bool {
				if entries[i].Kind != entries[j].Kind {
					if c.Query("typeSort") == "desc" {
						return entries[i].Kind > entries[j].Kind
					}
					return entries[i].Kind < entries[j].Kind
				}
				if c.Query("nameSort") == "desc" {
					return entries[i].Name > entries[j].Name
				}
				return entries[i].Name < entries[j].Name
			})
			total := len(entries)
			offset = min(offset, total)
			writeManagementPage(c, page, size, total, entries[offset:min(offset+size, total)])
		case "resolve-path", "resolve-link":
			var item struct {
				Path      string `json:"path"`
				Directory bool   `json:"directory"`
			}
			if err := containerToolJSON(ctx, id, &item, "resolve-stat", location); err != nil {
				fileDockerError(c, err)
				return
			}
			if _, err := dockerPath(item.Path); err != nil {
				fileDockerError(c, err)
				return
			}
			c.JSON(http.StatusOK, item)
		case "size":
			c.Header("Cache-Control", "no-store")
			var result struct {
				Size    int64 `json:"size"`
				Skipped int   `json:"skipped"`
			}
			if err := containerToolJSON(ctx, id, &result, "size", location); err != nil {
				fileDockerError(c, err)
				return
			}
			c.JSON(http.StatusOK, result)
		case "details":
			var item struct {
				dockerBrowserEntry
				Mode os.FileMode
				UID  uint32
				GID  uint32
			}
			if err := containerToolJSON(ctx, id, &item, "stat", location); err != nil {
				fileDockerError(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"size": item.Size, "modified": item.Modified, "mode": item.Mode.Perm(),
				"linkTarget": item.LinkTarget, "ownership": gin.H{"uid": item.UID, "gid": item.GID}})
		case "inspect", "content":
			data, err := containerToolRead(ctx, id, location)
			if err != nil {
				fileDockerError(c, err)
				return
			}
			mime := http.DetectContentType(data)
			if operation == "content" {
				c.Header("X-Content-Type-Options", "nosniff")
				if !strings.HasPrefix(mime, "image/") && !strings.HasPrefix(mime, "video/") {
					mime = "application/octet-stream"
				}
				c.Data(http.StatusOK, mime, data)
				return
			}
			kind := "binary"
			switch {
			case strings.HasPrefix(mime, "image/"):
				kind = "image"
			case strings.HasPrefix(mime, "video/"):
				kind = "video"
			case utf8.Valid(data) && !bytes.ContainsRune(data, 0):
				c.JSON(http.StatusOK, gin.H{"kind": "text", "text": string(data), "encoding": "UTF-8", "version": dockerFileVersion(data)})
				return
			}
			c.JSON(http.StatusOK, gin.H{"kind": kind})
		default:
			c.Status(http.StatusNotFound)
		}
	})
}
