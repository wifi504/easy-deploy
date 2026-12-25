package server

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenSearchReportRequiresPublishedOwnerMetadata(t *testing.T) {
	base := t.TempDir()
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	finished := time.Date(2026, 12, 25, 11, 20, 12, 123456789, time.UTC)
	metadata := fileSearchReportMetadata{
		TaskID: "task", Owner: 7, Directory: "/test", Keywords: []string{"关键字"},
		StartedAt: time.Now().UTC(), FinishedAt: &finished, State: searchReportCancelled, Skipped: 123456,
	}
	pending := metadata
	pending.State, pending.Skipped = searchReportPending, 0
	pending.FinishedAt = nil
	if len(pending.header()) != len(metadata.header()) {
		t.Fatal("写入最终计数时报告头部的长度发生了变化")
	}
	for name, content := range map[string][]byte{
		"search-1.txt":  append(metadata.header(), []byte("测试结果\n")...),
		"search-2.txt":  []byte("旧报告\n"),
		".search-3.tmp": metadata.header(),
	} {
		if err := os.WriteFile(filepath.Join(base, name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	file, got, err := openFileSearchReport(root, "search-1.txt", 7)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(file)
	file.Close()
	if err != nil || string(body) != "测试结果\n" {
		t.Fatalf("正文读取位置不正确：%q，%v", body, err)
	}
	if got.Directory != metadata.Directory || got.State != searchReportCancelled || got.Skipped != metadata.Skipped ||
		got.FinishedAt == nil || !got.FinishedAt.Equal(finished) || got.Keywords[0] != "关键字" {
		t.Fatalf("报告元数据错误：%+v", got)
	}
	for _, name := range []string{"search-2.txt", ".search-3.tmp", "../search-1.txt"} {
		if _, _, err := openFileSearchReport(root, name, 7); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s 不应出现在历史中：%v", name, err)
		}
	}
	if _, _, err := openFileSearchReport(root, "search-1.txt", 8); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("其他用户不应能访问报告：%v", err)
	}
}
