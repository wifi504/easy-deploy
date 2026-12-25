package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func searchProcessLimits(input fileSearchInput) taskProcessLimits {
	return taskProcessLimits{
		CPUQuota: archiveCPUQuota(input.CPUPercent, 0, archiveCPUCount()), MemoryMiB: input.MemoryMiB,
	}
}

func checkFileSearchProcess(input fileSearchInput) error {
	if _, err := fs.Stat(bundledArchiveTools, "archive-tools/bwrap"); err != nil {
		return errors.New("当前构建未包含文件搜索所需的 Bubblewrap，请使用 Linux 发布制品")
	}
	return searchProcessLimits(input).check(archiveTools())
}

type fileSearchEvent struct {
	Output  string         `json:"output"`
	Done    bool           `json:"done,omitempty"`
	Hit     *fileSearchHit `json:"hit,omitempty"`
	Skipped int64          `json:"skipped,omitempty"`
}

type fileSearchHit struct {
	Path       string   `json:"path"`
	Keywords   []string `json:"keywords,omitempty"`
	SkipReason string   `json:"skipReason,omitempty"`
}

type fileSearchWorkerInput struct {
	fileSearchInput
	Excluded string `json:"excluded"`
}

// RunFileSearchWorker 在只读挂载的搜索目录内执行后台扫描。
func RunFileSearchWorker(input io.Reader, output io.Writer) error {
	var request fileSearchWorkerInput
	if err := json.NewDecoder(io.LimitReader(input, 64<<10)).Decode(&request); err != nil {
		return errors.New("无法读取搜索参数")
	}
	if _, err := request.validate(); err != nil {
		return errors.New("搜索参数无效")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	stream := json.NewEncoder(output)
	var mu sync.Mutex
	send := func(event fileSearchEvent) {
		mu.Lock()
		defer mu.Unlock()
		if stream.Encode(event) != nil {
			stop()
		}
	}
	result, skipped, err := scanFileSearch(ctx, "/input", ".", request.fileSearchInput, request.Excluded, func(snapshot string, skipped int64) {
		send(fileSearchEvent{Output: snapshot, Skipped: skipped})
	}, func(hit fileSearchHit) {
		send(fileSearchEvent{Hit: &hit})
	})
	return errors.Join(err, stream.Encode(fileSearchEvent{Output: result, Done: true, Skipped: skipped}))
}

func fileSearchTaskHandler(base, dataDir string) auth.TaskHandler {
	return func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var input fileSearchInput
		if err := json.Unmarshal([]byte(task.Input), &input); err != nil {
			return "无法读取搜索参数", err
		}
		name, err := input.validate()
		if err != nil {
			return "搜索参数无效", err
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return "无法打开文件管理根目录", err
		}
		defer root.Close()
		info, err := regularOrDirectory(root, name)
		if err != nil || !info.IsDir() {
			return "搜索位置必须是可访问的目录", errFileType
		}
		if err := checkFileSearchProcess(input); err != nil {
			return err.Error(), err
		}
		staging, err := os.MkdirTemp(dataDir, "file-search-")
		if err != nil {
			return "无法创建搜索任务工作目录", err
		}
		defer os.RemoveAll(staging)
		if err := stageTaskTool(staging, "bwrap"); err != nil {
			return "无法准备搜索隔离工具", err
		}
		reports := fileSearchReportsDir(dataDir)
		if err := os.MkdirAll(reports, 0o700); err != nil {
			return "无法创建搜索报告目录", err
		}
		report, err := os.CreateTemp(reports, ".search-*.tmp")
		if err != nil {
			return "无法创建搜索报告", err
		}
		defer os.Remove(report.Name())
		defer report.Close()
		metadata := fileSearchReportMetadata{
			TaskID: task.ID, Owner: task.UserID, Directory: input.Path,
			Keywords: input.Keywords, StartedAt: time.Now().UTC(), State: searchReportPending, IgnoreCase: input.IgnoreCase,
		}
		if _, err := report.Write(metadata.header()); err != nil {
			return "无法写入搜索报告元数据", err
		}
		payload, _ := json.Marshal(fileSearchWorkerInput{fileSearchInput: input, Excluded: filepath.ToSlash(report.Name())})
		executable := fmt.Sprintf("/proc/%d/exe", os.Getpid())
		reader, writer := io.Pipe()
		defer reader.Close()
		result := make(chan fileSearchEvent, 1)
		var reportErr error
		go func() {
			defer reader.Close()
			decoder := json.NewDecoder(reader)
			rows := json.NewEncoder(report)
			var latest fileSearchEvent
			for {
				var event fileSearchEvent
				if err := decoder.Decode(&event); err != nil {
					result <- latest
					return
				}
				if event.Hit != nil {
					if reportErr == nil {
						reportErr = rows.Encode(event.Hit)
					}
					continue
				}
				latest = event
				if !event.Done {
					auth.ReportTaskOutput(ctx, event.Output)
				}
			}
		}()
		diagnostics := &dockerOutput{}
		process := taskProcess{
			root: root, tools: archiveTools(), limits: searchProcessLimits(input), staging: staging,
			executable: executable, target: "/search-worker", directory: "/input",
			args:   []string{"file-search-worker"},
			mounts: []taskProcessMount{{source: name, target: "/input"}},
			stdin:  strings.NewReader(string(payload)), stdout: writer, stderr: diagnostics,
		}
		err = process.run(ctx)
		_ = writer.Close()
		latest := <-result
		finished := time.Now().UTC()
		metadata.FinishedAt = &finished
		cause := context.Cause(ctx)
		metadata.Skipped = latest.Skipped
		switch {
		case errors.Is(cause, auth.ErrTaskCancelled):
			metadata.State = searchReportCancelled
		case err != nil || cause != nil || !latest.Done:
			metadata.State = searchReportFailed
		default:
			metadata.State = searchReportSucceeded
		}
		// 完成时间、状态和计数使用固定宽度，可以原位更新头部。
		_, headerErr := report.WriteAt(metadata.header(), 0)
		reportErr = errors.Join(reportErr, headerErr, report.Close())
		finalName := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(report.Name()), "."), ".tmp") + ".txt"
		if reportErr == nil {
			directory, openErr := os.OpenRoot(reports)
			if openErr == nil {
				reportErr = renameManagedNoReplace(directory, filepath.Base(report.Name()), finalName)
				directory.Close()
			} else {
				reportErr = openErr
			}
		}
		if reportErr != nil {
			return strings.TrimSpace(latest.Output + "\n无法保存完整搜索报告：" + reportErr.Error()), reportErr
		}
		latest.Output = strings.TrimSpace(latest.Output) + "\n搜索报告：" + filepath.Join(reports, finalName)
		if cause != nil {
			return latest.Output, cause
		}
		if err != nil || !latest.Done {
			message := strings.TrimSpace(string(diagnostics.data))
			if message == "" {
				message = "搜索进程意外退出"
				if input.MemoryMiB > 0 {
					message += "，请检查任务内存上限"
				}
			}
			return strings.TrimSpace(latest.Output + "\n" + message), errors.Join(err, errors.New(message))
		}
		return latest.Output, nil
	}
}
