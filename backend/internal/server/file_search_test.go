package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestFileSearchTask(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	for filename, data := range map[string]string{
		"sub/both.txt": strings.Repeat("x", (64<<10)-2) + "a.b\nsecond",
		"single.txt":   "a.b",
		"case.txt":     "A.B\nsecond",
		"binary.bin":   "\x00a.b\nsecond",
		"oversize.txt": strings.Repeat("x", 1<<20) + "a.b\nsecond",
	} {
		if err := os.WriteFile(filepath.Join(base, filepath.FromSlash(filename)), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, match string
		ignoreCase  bool
	}{{"交集", "all", false}, {"并集", "any", false}, {"忽略大小写", "all", true}} {
		t.Run(tc.name, func(t *testing.T) {
			input := fileSearchInput{
				Path: "/", Keywords: []string{"a.b", "second"}, Match: tc.match, CPUPercent: 100, IOLevel: 100,
				IgnoreCase: tc.ignoreCase, MaxFileMiB: 1,
			}
			report := func(string, int64) {}
			matches := map[string][]string{}
			var mu sync.Mutex
			hit := func(result fileSearchHit) {
				mu.Lock()
				defer mu.Unlock()
				matches[result.Path] = result.Keywords
			}
			output, skipped, err := scanFileSearch(t.Context(), base, ".", input, "", report, hit)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output, "扫描进度 100%") || !slices.Equal(matches["/sub/both.txt"], input.Keywords) ||
				matches["/binary.bin"] != nil || matches["/oversize.txt"] != nil ||
				skipped != 2 ||
				(matches["/single.txt"] != nil) != (tc.match == "any") ||
				(matches["/case.txt"] != nil) != (tc.match == "any" || tc.ignoreCase) ||
				(tc.match == "any" && !slices.Equal(matches["/case.txt"], []string{"second"})) {
				t.Fatalf("搜索输出不符合预期：%s，命中 %v", output, matches)
			}
			ctx, cancel := context.WithCancelCause(t.Context())
			cancel(auth.ErrTaskCancelled)
			if _, _, err := scanFileSearch(ctx, base, ".", input, "", report, hit); !errors.Is(err, auth.ErrTaskCancelled) {
				t.Fatalf("搜索取消返回了 %v", err)
			}
		})
	}
}
