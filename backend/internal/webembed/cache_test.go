package webembed

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestPrepareWebCache(t *testing.T) {
	dataDir := t.TempDir()
	if root, err := prepare(dataDir, fstest.MapFS{}); err != nil || root != nil {
		t.Fatalf("无内嵌包：目录=%v，错误=%v", root, err)
	}

	first := webResources(t, "a", "第一个版本")
	check := func(resources fs.FS, expected string) {
		t.Helper()
		root, err := prepare(dataDir, resources)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		content, err := root.ReadFile("index.html")
		if err != nil || string(content) != expected {
			t.Fatalf("页面=%q，错误=%v，预期=%q", content, err, expected)
		}
	}
	check(first, "第一个版本")
	index := filepath.Join(dataDir, "web", "index.html")
	if err := os.WriteFile(index, []byte("同版本本地改动"), 0600); err != nil {
		t.Fatal(err)
	}
	check(first, "同版本本地改动")

	second := webResources(t, "b", "第二个版本")
	broken := webResources(t, "b", "损坏的版本")
	broken["bundle/web.tar.gz"].Data = []byte("坏包")
	if _, err := prepare(dataDir, broken); err == nil {
		t.Fatal("损坏的归档应当报错")
	}
	check(first, "同版本本地改动")
	check(second, "第二个版本")
	if err := os.Remove(filepath.Join(dataDir, "web", versionFile)); err != nil {
		t.Fatal(err)
	}
	check(second, "第二个版本")
}

func TestEmbeddedWebBundle(t *testing.T) {
	handler, closeWeb, err := Prepare(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer closeWeb()
	if handler == nil {
		t.Skip("开发构建没有内嵌前端资源")
	}
	for url, status := range map[string]int{
		"/": http.StatusOK, "/files": http.StatusOK, "/.version": http.StatusNotFound,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, url, nil))
		if response.Code != status {
			t.Fatalf("%s 状态码=%d，预期=%d", url, response.Code, status)
		}
	}
}

func webResources(t *testing.T, version, content string) fstest.MapFS {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(compressed)
	if err := archive.WriteHeader(&tar.Header{Name: "./index.html", Mode: 0600, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{
		"bundle/web.tar.gz":  {Data: buffer.Bytes()},
		"bundle/web.version": {Data: []byte(strings.Repeat(version, 64))},
	}
}
