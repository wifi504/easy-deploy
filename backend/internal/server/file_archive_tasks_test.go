package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestArchiveWorkspaceFallsBackWithoutStagingInsideItsSource(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, dir := range []string{"source", "output"} {
		if err = root.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	data := filepath.Join(root.Name(), "source", "panel-data")
	if err = os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err = root.WriteFile(".easy-deploy", []byte("占用挂载点根目录的暂存路径"), 0o600); err != nil {
		t.Fatal(err)
	}
	stage, err := createFileWorkspace(root, data, "output", "archives", "job", []string{"source"})
	if expected := filepath.Join("output", ".easy-deploy", "archives", "job"); err != nil || stage != expected {
		t.Fatalf("归档暂存路径应回退到输出目录：%q，%v", stage, err)
	}
	readme, err := root.ReadFile(filepath.Join("output", ".easy-deploy", "README"))
	if err != nil || string(readme) != fileWorkspaceReadme {
		t.Fatalf("回退目录缺少说明：%v", err)
	}
}

func TestFileWorkspacePrefersPanelDataOnSameMount(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err = transferMountID(root, "."); err != nil {
		t.Skip("当前环境无法核对挂载点")
	}
	const dataName = ".easy-deploy"
	if err = root.Mkdir(dataName, 0o700); err != nil {
		t.Fatal(err)
	}
	stage, err := createFileWorkspace(root, filepath.Join(root.Name(), dataName), ".", "archives", "job", nil)
	if expected := filepath.Join(dataName, "archives", "job"); err != nil || stage != expected {
		t.Fatalf("同挂载点应优先使用主数据目录：%q，%v", stage, err)
	}
	if _, err = root.Lstat(filepath.Join(dataName, "README")); !os.IsNotExist(err) {
		t.Fatalf("主数据目录不应写入暂存说明：%v", err)
	}
}

func TestArchiveVolumesFindFirstPart(t *testing.T) {
	for _, tc := range []struct {
		name, format string
		parts        []string
	}{
		{"backup.zip.002", "zip", []string{"backup.zip.001", "backup.zip.002"}},
		{"backup.7z.002", "7z", []string{"backup.7z.001", "backup.7z.002"}},
		{"backup.tar.gz.000002", "tar.gz", []string{"backup.tar.gz.000001", "backup.tar.gz.000002"}},
		{"backup.part02.rar", "rar", []string{"backup.part01.rar", "backup.part02.rar"}},
		{"backup.r00", "rar", []string{"backup.rar", "backup.r00"}},
		{"backup.z01", "zip", []string{"backup.zip", "backup.z01"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := os.OpenRoot(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			for _, part := range tc.parts {
				if err := root.WriteFile(part, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			runner := archiveRuntime{root: root}
			got, err := runner.archiveParts(tc.name)
			if err != nil || !reflect.DeepEqual(got, tc.parts) || archiveFormat(tc.name) != tc.format {
				t.Fatalf("分卷解析错误：%v, %v", got, err)
			}
			if err := root.Remove(tc.parts[0]); err != nil {
				t.Fatal(err)
			}
			if _, err := runner.archiveParts(tc.name); err == nil {
				t.Fatal("接受了缺少首卷的压缩包")
			}
		})
	}
}

func TestArchiveCPUSet(t *testing.T) {
	if got := parseArchiveCPUs("0-2,5,8-9"); !reflect.DeepEqual(got, []string{"0", "1", "2", "5", "8", "9"}) {
		t.Fatalf("CPU 列表解析错误：%v", got)
	}
	if got := parseArchiveCPUs("4-2"); got != nil {
		t.Fatalf("接受了无效 CPU 范围：%v", got)
	}
}

func TestArchiveProgressOutput(t *testing.T) {
	var updates []string
	output := archiveProgressOutput{progress: func(status string) {
		updates = append(updates, status)
	}}
	for _, chunk := range []string{"  0M Scan\r  0", "% input.txt\b\b  4", "2% + input.txt\r", "75%\nERROR: archive failed"} {
		_, _ = output.Write([]byte(chunk))
	}
	output.flush()
	if !reflect.DeepEqual(updates, []string{"已处理 0 MiB", "当前处理进度：0%", "当前处理进度：42%", "当前处理进度：75%"}) {
		t.Fatalf("归档进度：%v", updates)
	}
	if got := string(output.diagnostics.data); got != "ERROR: archive failed\n" {
		t.Fatalf("归档诊断：%q", got)
	}
}

func TestArchiveConsoleOutputUpdatesBeforeExit(t *testing.T) {
	output := &archiveProgressOutput{password: "test-password"}
	var snapshots []string
	output.updated = func() {
		snapshots = append(snapshots, string(output.diagnostics.data))
	}
	_, _ = output.Write([]byte("Opening archive\nPassword: test-"))
	_, _ = output.Write([]byte("password\n"))
	if !reflect.DeepEqual(snapshots, []string{"Opening archive\n", "Opening archive\nPassword: [密码已隐藏]\n"}) {
		t.Fatalf("实时控制台输出：%q", snapshots)
	}
}

func TestArchiveCPUQuotaUsesWholeHostPercentage(t *testing.T) {
	for _, tc := range []struct {
		percent, legacy, total, want int
	}{
		{10, 0, 16, 160},
		{25, 0, 1, 25},
		{100, 0, 16, 0},
		{0, 2, 16, 200},
	} {
		if got := archiveCPUQuota(tc.percent, tc.legacy, tc.total); got != tc.want {
			t.Fatalf("CPU 配额计算错误：%d，预期 %d", got, tc.want)
		}
	}
}

func TestArchiveSplitAndJoin(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const source = "backup.tar.gz"
	const content = "example archive payload"
	if err := root.WriteFile(source, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := archiveRuntime{root: root}
	if err := runner.splitArchive(t.Context(), source, 8); err != nil {
		t.Fatal(err)
	}
	parts, err := runner.archiveParts(source + ".002")
	if err != nil || len(parts) != 3 {
		t.Fatalf("分卷结果错误：%v, %v", parts, err)
	}
	if err := runner.joinArchive(t.Context(), parts, "joined"); err != nil {
		t.Fatal(err)
	}
	data, err := root.ReadFile("joined")
	if err != nil || string(data) != content {
		t.Fatalf("分卷还原错误：%q, %v", data, err)
	}
}

func TestArchiveCannotWriteIntoItsInput(t *testing.T) {
	input := fileArchiveInput{
		Action: "compress", Paths: []string{"/source"}, Destination: "/source/output", Name: "archive", Format: "zip",
	}
	if err := input.validate(); err == nil {
		t.Fatal("允许把压缩输出写入输入目录")
	}
	input.Destination = "/source-other"
	if err := input.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveAuditRecordsPathsAndResult(t *testing.T) {
	store, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	input := fileArchiveInput{
		Action: "compress", Paths: []string{"/source/file"}, Destination: "/backup", Name: "archive", Format: "zip", VolumeMiB: 10,
		Actor: auth.User{ID: 7, Username: "operator"}, PasswordRef: "private-reference",
	}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	task := auth.BackgroundTask{UserID: 7, Input: string(payload)}
	for _, failure := range []error{nil, errors.New("private-command-output")} {
		handler := fileArchiveAuditHandler(store, func(context.Context, auth.BackgroundTask) (string, error) {
			return "private-command-output", failure
		})
		if _, err := handler(ctx, task); !errors.Is(err, failure) {
			t.Fatalf("归档任务结果：%v", err)
		}
	}
	events, err := store.PanelAudit(ctx, 10, 0)
	if err != nil || len(events) != 2 {
		t.Fatalf("审计记录：%+v, %v", events, err)
	}
	for index, result := range []string{"失败", "成功"} {
		event := events[index]
		if event.Domain != auth.AuditFiles || event.Action != "file-archive-compress" || event.ActorID != 7 || event.ActorUsername != "operator" ||
			event.TargetUsername != "/backup/archive.zip.volumes" || !strings.Contains(event.Detail, "/source/file") ||
			!strings.HasSuffix(event.Detail, "（"+result+"）") || strings.Contains(event.Detail, "private") {
			t.Fatalf("审计内容错误：%+v", event)
		}
	}
}

func TestBundledArchiveRoundTrip(t *testing.T) {
	input := fileArchiveInput{
		Action: "compress", Paths: []string{"/source"}, Destination: "/", Name: "backup", Format: "tar.gz", VolumeMiB: 1,
	}
	runtime, err := prepareArchiveRuntime(input)
	if err != nil {
		if os.Getenv("EASY_DEPLOY_TEST_BUNDLED_ARCHIVE") == "1" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	base := t.TempDir()
	dataDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "source"), 0o700); err != nil {
		t.Fatal(err)
	}
	const content = "Easy Deploy 归档测试"
	if err := os.WriteFile(filepath.Join(base, "source", "file.txt"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	runtime.root, runtime.output = root, "probe"
	runtime.dataDir = dataDir
	if err := root.Mkdir("probe", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := runtime.run(t.Context(), nil, nil, "i"); err != nil {
		if os.Getenv("EASY_DEPLOY_TEST_BUNDLED_ARCHIVE") == "1" {
			t.Fatalf("归档隔离环境不可用：%v\n%s", err, runtime.log.String())
		}
		t.Skipf("归档隔离环境不可用：%s", runtime.log.String())
	}
	run := func(input fileArchiveInput) {
		t.Helper()
		payload, _ := json.Marshal(input)
		output, err := fileArchiveTaskHandler(base, dataDir)(context.Background(), auth.BackgroundTask{Input: string(payload)})
		if err != nil {
			t.Fatalf("%s：%v", output, err)
		}
	}
	run(input)
	run(fileArchiveInput{
		Action: "extract", Paths: []string{"/backup.tar.gz.volumes/backup.tar.gz.001"}, Destination: "/", Name: "restored",
	})
	data, err := os.ReadFile(filepath.Join(base, "restored", "source", "file.txt"))
	if err != nil || strings.TrimSpace(string(data)) != content {
		t.Fatalf("解压结果错误：%q, %v", data, err)
	}
	const passwordRef = "bundled-archive-round-trip"
	const password = "test-archive-password"
	defer archivePasswords.Delete(passwordRef)
	for _, format := range []string{"zip", "7z"} {
		archivePasswords.Store(passwordRef, password)
		run(fileArchiveInput{
			Action: "compress", Paths: []string{"/source/file.txt"}, Destination: "/", Name: "protected",
			Format: format, PasswordRef: passwordRef,
		})
		archivePasswords.Store(passwordRef, password)
		run(fileArchiveInput{
			Action: "extract", Paths: []string{"/protected." + format}, Destination: "/", Name: "restored-" + format,
			PasswordRef: passwordRef,
		})
		data, err := os.ReadFile(filepath.Join(base, "restored-"+format, "file.txt"))
		if err != nil || string(data) != content {
			t.Fatalf("%s 带密码解压结果错误：%q, %v", format, data, err)
		}
	}
	if entries, err := os.ReadDir(dataDir); err != nil || len(entries) != 0 {
		t.Fatalf("归档工具未清理：%v, %v", entries, err)
	}
}
