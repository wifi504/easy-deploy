package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestTransferCleanupPrunesEmptyTargetStage(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("暂存目录权限检查依赖 Linux")
	}
	base := t.TempDir()
	data := filepath.Join(base, ".easy-deploy")
	target := filepath.Join("disk", ".easy-deploy")
	first := filepath.Join(target, "transfers", "first")
	second := filepath.Join(target, "transfers", "second")
	archive := filepath.Join(target, "archives", "active")
	for _, name := range []string{data, filepath.Join(base, first), filepath.Join(base, second), filepath.Join(base, archive)} {
		if err := os.MkdirAll(name, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	store, err := auth.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	transfers := &fileTransfers{store: store}
	readme := filepath.Join(target, "README")
	if err = root.WriteFile(readme, []byte(transferStageReadme), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = writeWorkspaceReadme(root, data, target); err != nil {
		t.Fatal(err)
	}
	if contents, err := root.ReadFile(readme); err != nil || string(contents) != fileWorkspaceReadme {
		t.Fatalf("目标盘暂存目录应包含说明：%v", err)
	}
	if err = transfers.removeStage(root, first, false); err != nil {
		t.Fatal(err)
	}
	if _, err = root.Stat(second); err != nil {
		t.Fatalf("其他传输暂存目录应保留：%v", err)
	}
	if _, err = root.Stat(readme); err != nil {
		t.Fatalf("仍有上传任务时应保留说明：%v", err)
	}
	if err = transfers.removeStage(root, second, true); err != nil {
		t.Fatal(err)
	}
	if _, err = root.Stat(readme); err != nil {
		t.Fatalf("仍有归档任务时应保留说明：%v", err)
	}
	if err = removeFileWorkspace(root, data, archive, true); err != nil {
		t.Fatal(err)
	}
	if _, err = root.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("目标盘上的空暂存目录应移除：%v", err)
	}
	if _, err = os.Stat(data); err != nil {
		t.Fatalf("面板数据目录应保留：%v", err)
	}
}

func TestTransferPacingAccountsForIOTime(t *testing.T) {
	var schedule transferSchedule
	const rate = 12_500_000
	start := time.Unix(0, 0)
	const block = 32_000
	const interval = 2560 * time.Microsecond
	if delay := schedule.delay(start, block, rate); delay != interval {
		t.Fatalf("首块限速等待：%s", delay)
	}
	if delay := schedule.delay(start.Add(interval+time.Millisecond), block, rate); delay != interval-time.Millisecond {
		t.Fatalf("下一个块应计入网络写入耗时：%s", delay)
	}
	if delay := schedule.delay(start.Add(time.Second), block, rate); delay != interval {
		t.Fatalf("连接阻塞后应重新计算发送节拍：%s", delay)
	}
}

func TestConcurrentUploadsShareBatchRate(t *testing.T) {
	transfers := &fileTransfers{}
	start := time.Now()
	var uploads sync.WaitGroup
	for range 3 {
		pacer, release := transfers.uploadPacer("batch")
		uploads.Go(func() {
			defer release()
			reader := &transferReader{ctx: t.Context(), reader: strings.NewReader(strings.Repeat("x", 10)), rate: 100, pacer: pacer}
			if n, err := io.Copy(io.Discard, reader); n != 10 || err != nil {
				t.Errorf("读取分片：%d 字节，%v", n, err)
			}
		})
	}
	uploads.Wait()
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Fatalf("并发上传超过批次总限速：%s", elapsed)
	}
}

func TestFileTransferResumesAfterReopeningStore(t *testing.T) {
	base := t.TempDir()
	dataDir := filepath.Join(base, ".easy-deploy")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := auth.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	code, err := store.IssueAdminCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Setup(t.Context(), code, "fixture", "fixture-password"); err != nil {
		t.Fatal(err)
	}
	router := func() *gin.Engine {
		router := gin.New()
		group := router.Group("/files", func(c *gin.Context) { c.Set("panelUser", &auth.User{ID: 1}) })
		(&fileManager{base: base}).registerFileTransfers(group, store)
		return router
	}()
	request := func(method, path, body string, headers map[string]string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/files"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body)
		}
		return response
	}
	parseID := func(response *httptest.ResponseRecorder) string {
		t.Helper()
		var result struct{ ID string }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.ID == "" {
			t.Fatalf("传输 ID：%s", response.Body)
		}
		return result.ID
	}
	create := `{"kind":"upload","path":"/joined.txt","size":6,"requestId":"123456789012345678901234567890ab"}`
	id := parseID(request("POST", "/transfers", create, nil, 201))
	if existing := parseID(request("POST", "/transfers", create, nil, 200)); existing != id {
		t.Fatal("重复创建产生了新会话")
	}
	path := "/transfers/" + id
	patch := func(offset int, chunk string, status int) {
		t.Helper()
		request("PATCH", path, chunk, map[string]string{
			"Upload-Offset": fmt.Sprint(offset), "Upload-Length": fmt.Sprint(len(chunk)), "Upload-SHA256": fmt.Sprintf("%x", sha256.Sum256([]byte(chunk))),
		}, status)
	}
	patch(0, "abc", 200)
	patch(0, "abc", 409)
	if _, err = os.Stat(filepath.Join(base, "joined.txt")); !os.IsNotExist(err) {
		t.Fatalf("半成品提前发布：%v", err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = auth.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	router = gin.New()
	group := router.Group("/files", func(c *gin.Context) { c.Set("panelUser", &auth.User{ID: 1}) })
	(&fileManager{base: base}).registerFileTransfers(group, store)
	checkpoint := request("GET", path+"?verifyPrefix=1", "", nil, 200)
	if want := fmt.Sprintf("%x", sha256.Sum256([]byte("abc"))); !strings.Contains(checkpoint.Body.String(), want) {
		t.Fatalf("已保存分片的校验值：%s", checkpoint.Body)
	}
	request("PATCH", path, "def", map[string]string{
		"Upload-Offset": "3", "Upload-Length": "3", "Upload-SHA256": fmt.Sprintf("%x", sha256.Sum256([]byte("bad"))),
	}, http.StatusBadRequest)
	patch(3, "def", 200)
	request("POST", path+"/finish", "", nil, 200)
	request("POST", path+"/finish", "", nil, 200)
	if data, err := os.ReadFile(filepath.Join(base, "joined.txt")); err != nil || string(data) != "abcdef" {
		t.Fatalf("上传文件：%q %v", data, err)
	}
	download := parseID(request("POST", "/transfers", `{"kind":"download","path":"/joined.txt","name":"renamed.txt"}`, nil, 201))
	rangePath := "/transfers/" + download + "/download"
	info := request("HEAD", rangePath, "", nil, http.StatusOK)
	response := request("GET", rangePath, "", map[string]string{"Range": "bytes=3-", "If-Range": info.Header().Get("ETag")}, http.StatusPartialContent)
	if response.Body.String() != "def" || !strings.Contains(response.Header().Get("Content-Disposition"), "renamed.txt") {
		t.Fatalf("下载范围或文件名：%s %v", response.Body, response.Header())
	}
	if err = os.WriteFile(filepath.Join(base, "joined.txt"), []byte("new version"), 0o600); err != nil {
		t.Fatal(err)
	}
	request("GET", rangePath, "", map[string]string{"Range": "bytes=3-"}, http.StatusConflict)
}
