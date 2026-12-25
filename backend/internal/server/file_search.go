package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const fileSearchTaskKind = "file-search"

var (
	errSearchBinary = errors.New("判定为二进制文件")
	errSearchSize   = errors.New("超过单文件大小上限")
)

type fileSearchInput struct {
	Path       string   `json:"path"`
	Keywords   []string `json:"keywords"`
	Match      string   `json:"match"`
	CPUPercent int      `json:"cpuPercent"`
	IOLevel    int      `json:"ioLevel"`
	ReadMiB    *int     `json:"readMiB,omitempty"`
	MemoryMiB  int      `json:"memoryMiB"`
	IgnoreCase bool     `json:"ignoreCase"`
	MaxFileMiB int64    `json:"maxFileMiB"`
	Workers    int      `json:"workers"`
}

func (input fileSearchInput) validate() (string, error) {
	name, err := managedPath(input.Path)
	if err != nil {
		return "", err
	}
	if len(input.Keywords) == 0 || len(input.Keywords) > 32 ||
		(input.Match != "all" && input.Match != "any") ||
		input.CPUPercent < 1 || input.CPUPercent > 100 ||
		input.MemoryMiB < 0 || input.MemoryMiB > maxTaskMemoryMiB || input.MaxFileMiB < 0 || input.MaxFileMiB > 1<<30 ||
		input.Workers < 0 || input.Workers > 128 {
		return "", fs.ErrInvalid
	}
	if input.ReadMiB == nil {
		if input.IOLevel < 1 || input.IOLevel > 100 {
			return "", fs.ErrInvalid
		}
	} else if *input.ReadMiB < 0 || *input.ReadMiB > 8192 {
		return "", fs.ErrInvalid
	}
	for _, word := range input.Keywords {
		if strings.TrimSpace(word) == "" || len(word) > 512 || strings.ContainsAny(word, "\r\n\x00") {
			return "", fs.ErrInvalid
		}
	}
	return name, nil
}

func enqueueFileSearch(store *auth.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input fileSearchInput
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		input.Match = "any"
		if _, err := input.validate(); err != nil {
			writeFileError(c, err)
			return
		}
		if err := checkFileSearchProcess(input); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		payload, _ := json.Marshal(input)
		id, err := store.EnqueueTask(c.Request.Context(), actor.ID, fileSearchTaskKind, "搜索文件 "+input.Path, string(payload))
		if err != nil {
			authError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"id": id})
	}
}

type fileSearchProgress struct {
	scanned, matched, skipped atomic.Int64
	discovered                atomic.Int64
	listed                    atomic.Bool
	mu                        sync.Mutex
	current                   string
}

func (p *fileSearchProgress) startFile(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current = name
}

func (p *fileSearchProgress) output(finished bool) string {
	scanned := p.scanned.Load()
	total := max(p.discovered.Load(), scanned)
	p.mu.Lock()
	defer p.mu.Unlock()
	matched := p.matched.Load()
	summary := fmt.Sprintf("已发现 %d · 已处理 %d · 命中 %d · 跳过 %d\n", total, scanned, matched, p.skipped.Load())
	if p.listed.Load() {
		percent := int64(0)
		if total > 0 {
			percent = min(100, 100*scanned/total)
		} else if finished {
			percent = 100
		}
		summary = fmt.Sprintf("扫描进度 %d%% · 已处理 %d / %d · 命中 %d · 跳过 %d\n", percent, scanned, total, matched, p.skipped.Load())
	}
	if !finished && p.current != "" {
		summary += fmt.Sprintf("正在扫描 %q\n", p.current)
	}
	return summary
}

// 限速按所有扫描协程申请读取的字节计量，避免各协程各自占用整条带宽。
type fileSearchReadLimit struct {
	mu   sync.Mutex
	next time.Time
	mib  int
}

func (limit *fileSearchReadLimit) wait(ctx context.Context, size int) error {
	if limit.mib == 0 || size == 0 {
		return context.Cause(ctx)
	}
	limit.mu.Lock()
	start := time.Now()
	if limit.next.After(start) {
		start = limit.next
	}
	limit.next = start.Add(time.Duration(size) * time.Second / time.Duration(limit.mib<<20))
	deadline := limit.next
	limit.mu.Unlock()
	return waitFileSearch(ctx, time.Until(deadline))
}

func waitFileSearch(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return context.Cause(ctx)
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return context.Cause(ctx)
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func walkFileSearch(ctx context.Context, root *os.Root, name string, allDisks bool, visit func(string) error, skip func()) error {
	return fs.WalkDir(root.FS(), filepath.ToSlash(name), func(file string, entry fs.DirEntry, err error) error {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		if err != nil {
			if file == filepath.ToSlash(name) {
				return err
			}
			skip()
			return nil
		}
		if entry.IsDir() {
			if allDisks && (file == "run" || file == "dev" || file == "proc" || file == "sys") {
				skip()
				return fs.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			return visit(filepath.FromSlash(file))
		}
		skip()
		return nil
	})
}

func scanFileSearch(ctx context.Context, base, name string, input fileSearchInput, excluded string, report func(string, int64), hit func(fileSearchHit)) (string, int64, error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return "无法打开文件管理根目录", 0, err
	}
	defer root.Close()
	workers := input.Workers
	if workers == 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	// 旧任务用 100 表示不限。新任务用 0 表示不限，100 可作为实际速率。
	readMiB := input.IOLevel
	if input.ReadMiB != nil {
		readMiB = *input.ReadMiB
	} else if readMiB == 100 {
		readMiB = 0
	}
	limit := fileSearchReadLimit{mib: readMiB}
	progress := fileSearchProgress{}
	files := make(chan string, max(32, workers*2))
	var group sync.WaitGroup
	matcher := newFileSearchMatcher(input.Keywords, input.IgnoreCase)
	for range workers {
		group.Go(func() {
			buffer := make([]byte, (64<<10)+matcher.overlap)
			var scratch []byte
			for file := range files {
				if ctx.Err() != nil {
					return
				}
				fullName := path.Join(input.Path, filepath.ToSlash(file))
				progress.startFile(fullName)
				matched, err := scanFileKeywords(ctx, root, file, input, matcher, &limit, buffer, &scratch)
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					progress.skipped.Add(1)
				} else if len(matched) > 0 {
					hit(fileSearchHit{Path: fullName, Keywords: matched})
					progress.matched.Add(1)
				}
				progress.scanned.Add(1)
			}
		})
	}
	walkDone := make(chan error, 1)
	excludedName, _ := strings.CutPrefix(excluded, strings.TrimSuffix(path.Clean(input.Path), "/")+"/")
	go func() {
		err := walkFileSearch(ctx, root, name, input.Path == "/", func(file string) error {
			if filepath.ToSlash(file) == excludedName {
				return nil
			}
			progress.discovered.Add(1)
			select {
			case files <- file:
				return nil
			case <-ctx.Done():
				return context.Cause(ctx)
			}
		}, func() { progress.skipped.Add(1) })
		progress.listed.Store(err == nil)
		close(files)
		group.Wait()
		walkDone <- err
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	report(progress.output(false), progress.skipped.Load())
	for {
		select {
		case err := <-walkDone:
			progress.startFile("")
			if err == nil {
				err = context.Cause(ctx)
			}
			return progress.output(err == nil), progress.skipped.Load(), err
		case <-ticker.C:
			report(progress.output(false), progress.skipped.Load())
		}
	}
}

func scanFileKeywords(ctx context.Context, root *os.Root, name string, input fileSearchInput, matcher *fileSearchMatcher, limit *fileSearchReadLimit, buffer []byte, scratch *[]byte) ([]string, error) {
	file, err := openManagedRegular(root, name, os.O_RDONLY)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errFileType
	}
	if input.MaxFileMiB > 0 && info.Size() > input.MaxFileMiB<<20 {
		return nil, errSearchSize
	}
	remaining := info.Size()
	found := uint32(0)
	prefix := 0
	first := true
	for remaining > 0 {
		readSize := int(min(remaining, int64(len(buffer)-matcher.overlap)))
		if err := limit.wait(ctx, readSize); err != nil {
			return nil, err
		}
		n, err := file.Read(buffer[prefix : prefix+readSize])
		data := buffer[:prefix+n]
		if first && !isSearchText(data[:min(len(data), 512)]) {
			return nil, errSearchBinary
		}
		matchData := data
		if matcher.ignoreCase {
			// 截掉块末尾尚未读完整的字符，下一个块会借助重叠区重新匹配。
			if int64(n) < remaining && err != io.EOF {
				matchData = completeSearchRunes(matchData)
			}
			if prefix > 0 {
				for start := 0; start < utf8.UTFMax-1 && len(matchData) > 0 && !utf8.RuneStart(matchData[0]); start++ {
					matchData = matchData[1:]
				}
			}
		}
		first = false
		found = matcher.match(matchData, found, scratch)
		if found == matcher.all {
			return input.Keywords, nil
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		prefix = min(matcher.overlap, len(data))
		copy(buffer, data[len(data)-prefix:])
		remaining -= int64(n)
	}
	var matches []string
	if input.Match == "any" {
		for i, word := range input.Keywords {
			if found&(uint32(1)<<uint(i)) != 0 {
				matches = append(matches, word)
			}
		}
	}
	return matches, nil
}

func isSearchText(sample []byte) bool {
	ascii, controls := 0, 0
	for _, b := range sample {
		if b == 0 {
			return false
		}
		if b < 128 {
			ascii++
			if (b < ' ' && (b < '\t' || b > '\r')) || b == 127 {
				controls++
			}
		}
	}
	return ascii == 0 || controls*20 < ascii
}
