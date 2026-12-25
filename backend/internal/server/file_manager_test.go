package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestManagedDeleteNonEmptyDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "folder", "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	manager := &fileManager{base: dir}
	router := gin.New()
	router.POST("/change", manager.changeManagedFile)
	for _, test := range []struct {
		action string
		path   string
		status int
	}{
		{"delete", "/folder", http.StatusConflict},
		{"force-delete", "/folder", http.StatusBadRequest},
	} {
		request := httptest.NewRequest(http.MethodPost, "/change?path="+test.path, strings.NewReader(`{"action":"`+test.action+`"}`))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != test.status || (test.action == "delete" && !strings.Contains(response.Body.String(), "目录不为空")) {
			t.Fatalf("%s %s: %d %s", test.action, test.path, response.Code, response.Body.String())
		}
	}
	output, err := fileDeleteTaskHandler(dir)(context.Background(), auth.BackgroundTask{Input: `{"paths":["/","/folder"]}`})
	if err == nil || !strings.Contains(output, "删除失败") || !strings.Contains(output, "已删除") {
		t.Fatalf("任务部分失败：%s, %v", output, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "folder")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("目录仍然存在: %v", err)
	}
}

func TestManagedDeleteLinkKeepsTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "file")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", link); err != nil {
		t.Skipf("无法创建符号链接：%v", err)
	}
	manager := &fileManager{base: dir}
	router := gin.New()
	router.POST("/change", manager.changeManagedFile)
	request := httptest.NewRequest(http.MethodPost, "/change?path=/link", strings.NewReader(`{"action":"delete"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("删除符号链接：%d %s", response.Code, response.Body.String())
	}
	if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("符号链接仍然存在：%v", err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "keep" {
		t.Fatalf("链接目标发生变化：%q, %v", data, err)
	}
}

func TestManagedPasteDirectory(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.MkdirAll("source/nested", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("source/nested/file", []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, source := range []string{"source", "source_copy"} {
		if err := pasteManagedEntry(ctx, root, source, "/", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := pasteManagedEntry(ctx, root, "source", "/", false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"source_copy", "source_copy1", "source_copy2"} {
		data, err := root.ReadFile(filepath.Join(name, "nested", "file"))
		if err != nil || string(data) != "content" {
			t.Fatalf("%s: %q, %v", name, data, err)
		}
	}
	if _, err := root.Lstat("source"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("cut source was not removed: %v", err)
	}
	if err := pasteManagedEntry(ctx, root, "source_copy", "/source_copy/nested", true); !errors.Is(err, errFileType) {
		t.Fatalf("paste into descendant: %v", err)
	}
}

func TestManagedFileDirectoryPagination(t *testing.T) {
	dir := t.TempDir()
	for i := range 24 {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf("folder-%02d", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	manager := &fileManager{base: dir}
	router := gin.New()
	router.GET("/list", manager.serveFileDirectory)
	for page, count := range []int{10, 10, 4} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/list?page=%d", page+1), nil))
		var result struct {
			Items      []managedFile
			HasNext    bool
			TotalPages int
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK || len(result.Items) != count || result.TotalPages != 3 || result.HasNext != (page < 2) {
			t.Fatalf("page %d: %d %s", page+1, response.Code, response.Body.String())
		}
		if want := fmt.Sprintf("folder-%02d", page*10); result.Items[0].Name != want {
			t.Fatalf("page %d starts with %q, want %q", page+1, result.Items[0].Name, want)
		}
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/list?focus=folder-22", nil))
	var located struct {
		Items []managedFile
		Page  int
	}
	if err := json.Unmarshal(response.Body.Bytes(), &located); err != nil || response.Code != http.StatusOK ||
		located.Page != 3 || len(located.Items) != 4 || located.Items[2].Name != "folder-22" {
		t.Fatalf("focus: %d %s", response.Code, response.Body.String())
	}
}

func TestResolveFilePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "nested", "file.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	manager := &fileManager{base: dir}
	router := gin.New()
	router.GET("/resolve-path", manager.resolveFilePath)
	for _, test := range []struct {
		path      string
		directory bool
	}{
		{"/", true},
		{"/nested", true},
		{"/nested/file.txt", false},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/resolve-path?path="+test.path, nil))
		var result struct {
			Path      string
			Directory bool
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK ||
			result.Path != test.path || result.Directory != test.directory {
			t.Fatalf("%s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
}

func TestManagedLinkTarget(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../file", filepath.Join(dir, "nested", "link")); err != nil {
		t.Skipf("无法创建符号链接：%v", err)
	}
	for name, target := range map[string]string{
		"chain": "nested/link", "broken": "missing", "loop": "loop", "restricted": "../proc/self",
	} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if target, err := managedLinkTarget(root, "chain"); err != nil || target != "file" {
		t.Fatalf("chain = %q, %v", target, err)
	}
	for name, want := range map[string]error{"broken": fs.ErrNotExist, "loop": errLinkLoop, "restricted": fs.ErrPermission} {
		if _, err := managedLinkTarget(root, name); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
}

func TestManagedTextEncodings(t *testing.T) {
	for _, encoding := range []string{"utf8", "utf8bom", "utf16le", "utf16be"} {
		t.Run(encoding, func(t *testing.T) {
			const text = "配置 📝\r\n"
			raw := encodeManagedText(text, encoding)
			actual, detected, ok := managedText(raw)
			if !ok || detected != encoding || actual != text {
				t.Fatalf("managedText = %q, %q, %v", actual, detected, ok)
			}
		})
	}
	for _, raw := range [][]byte{{0, 16, 32}, {0xff, 0xfe, 0x00, 0xd8}, {0xc3, 0x28}} {
		if _, _, ok := managedText(raw); ok {
			t.Fatalf("non-text header accepted: %x", raw)
		}
	}
}

func TestManagedFileSaveConflictAndEncoding(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	before := encodeManagedText("旧值\r\n", "utf16le")
	if err := root.WriteFile("config.txt", before, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := saveManagedText(root, "config.txt", "误覆盖", "stale", false); !errors.Is(err, errFileConflict) {
		t.Fatalf("stale save = %v", err)
	}
	after := encodeManagedText("新值\r\n", "utf16le")
	original, err := root.Stat("config.txt")
	if err != nil {
		t.Fatal(err)
	}
	version, err := saveManagedText(root, "config.txt", "新值\r\n", fileVersion(before), false)
	if err != nil || version != fileVersion(after) {
		t.Fatalf("save = %q, %v", version, err)
	}
	actual, err := root.ReadFile("config.txt")
	if err != nil || !bytes.Equal(actual, after) {
		t.Fatalf("saved bytes = %x, %v", actual, err)
	}
	current, err := root.Stat("config.txt")
	if err != nil || !os.SameFile(original, current) {
		t.Fatalf("默认保存应保留原文件：%v", err)
	}
	if _, err := saveManagedText(root, "config.txt", "替换\r\n", version, true); err != nil {
		t.Fatal(err)
	}
	replacement, err := root.Stat("config.txt")
	if err != nil || os.SameFile(current, replacement) {
		t.Fatalf("强制写入应替换原文件：%v", err)
	}
}

func TestManagedFileConfinesAndPreventsOverwrite(t *testing.T) {
	for _, name := range []string{"/../file", "/etc/../file", "/proc/self", "/dev/null", "relative"} {
		if _, err := managedPath(name); err == nil {
			t.Fatalf("restricted path accepted: %q", name)
		}
	}
	directory := t.TempDir()
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("file", []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := createManagedFile(root, "file", bytes.NewBufferString("overwrite")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing upload = %v", err)
	}
	if err := os.Symlink("file", filepath.Join(directory, "link")); err == nil {
		if _, err := regularOrDirectory(root, "link"); !errors.Is(err, errFileType) {
			t.Fatalf("symbolic link = %v", err)
		}
	}
}

func TestManagedMediaUsesHeader(t *testing.T) {
	for _, test := range []struct {
		head, want string
	}{
		{"GIF89a", "image/gif"},
		{"<?xml version=\"1.0\"?><svg xmlns=\"http://www.w3.org/2000/svg\"/>", "image/svg+xml"},
		{"\x00\x00\x00\x18ftypavif", "image/avif"},
		{"<!doctype html><html><svg></svg></html>", ""},
	} {
		if actual := mediaContentType([]byte(test.head)); actual != test.want {
			t.Fatalf("mediaContentType(%q) = %q, want %q", test.head, actual, test.want)
		}
	}
}

func TestManagedFileHTTPPreviewAndSave(t *testing.T) {
	dir := t.TempDir()
	m := &fileManager{base: dir}
	video := append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), []byte("example")...)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	for name, data := range map[string][]byte{
		"video.mp4": video, "video.bin": video, "settings.bin": []byte("name: before\n"),
		"drawing.SVG": svg, "drawing.svg1": svg, "drawing.png": svg,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o640); err != nil {
			t.Fatal(err)
		}
	}
	router := gin.New()
	router.GET("/inspect", m.inspectManagedFile)
	router.GET("/content", m.serveManagedFile)
	router.POST("/change", m.changeManagedFile)

	rangeRequest := httptest.NewRequest(http.MethodGet, "/content?path=/video.mp4&preview=true", nil)
	rangeRequest.Header.Set("Range", "bytes=4-7")
	rangeResponse := httptest.NewRecorder()
	router.ServeHTTP(rangeResponse, rangeRequest)
	if rangeResponse.Code != http.StatusPartialContent || rangeResponse.Header().Get("Content-Type") != "video/mp4" || rangeResponse.Body.String() != "ftyp" {
		t.Fatalf("video preview: status=%d, headers=%v, data=%q", rangeResponse.Code, rangeResponse.Header(), rangeResponse.Body.String())
	}

	for path, want := range map[string]string{
		"video.bin": "binary", "drawing.SVG": "image", "drawing.svg1": "text", "drawing.png": "text",
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/inspect?path=/"+path, nil))
		var result struct{ Kind string }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusOK || result.Kind != want {
			t.Fatalf("inspect %s: %d %s; want %s", path, response.Code, response.Body.String(), want)
		}
	}

	inspect := httptest.NewRecorder()
	router.ServeHTTP(inspect, httptest.NewRequest(http.MethodGet, "/inspect?path=/settings.bin", nil))
	var result struct{ Kind, Text, Version string }
	if err := json.Unmarshal(inspect.Body.Bytes(), &result); err != nil || result.Kind != "text" || result.Text != "name: before\n" || result.Version == "" {
		t.Fatalf("inspect: %d %s", inspect.Code, inspect.Body.String())
	}
	payload, err := json.Marshal(map[string]string{"action": "save", "text": "name: after\n", "version": result.Version})
	if err != nil {
		t.Fatal(err)
	}
	saveRequest := httptest.NewRequest(http.MethodPost, "/change?path=/settings.bin", bytes.NewReader(payload))
	saveRequest.Header.Set("Content-Type", "application/json")
	save := httptest.NewRecorder()
	router.ServeHTTP(save, saveRequest)
	if save.Code != http.StatusNoContent || save.Header().Get("X-File-Version") == result.Version || save.Header().Get("X-File-Version") == "" {
		t.Fatalf("save: %d %v %s", save.Code, save.Header(), save.Body.String())
	}
}

func TestManagedDirectorySize(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "data", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{"data/a": "123", "data/nested/b": "4567", "outside": "ignored"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(path)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manager := &fileManager{base: dir}
	router := gin.New()
	router.GET("/size", manager.serveDirectorySize)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/size?path=/data", nil))
	if response.Code != http.StatusOK || response.Body.String() != "{\"size\":7}" {
		t.Fatalf("directory size: %d %s", response.Code, response.Body.String())
	}
}
