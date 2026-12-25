package server

import "testing"

func TestFileSearchMatcherPreservesOverlappingAndFoldedMatches(t *testing.T) {
	for _, tc := range []struct {
		name       string
		words      []string
		data       string
		ignoreCase bool
		want       uint32
	}{
		{"后缀与重叠", []string{"he", "she", "hers", "his"}, "ushers", false, 0b0111},
		{"共享失败转移", []string{"aab", "ab", "aaa", "b"}, "aaaab", false, 0b1111},
		{"保留原始大小写语义", []string{"KEY", "key"}, "key", false, 0b0010},
		{"Unicode 折叠", []string{"key", "ſ", "Σ", "absent"}, "KEY s ς", true, 0b0111},
		{"单个词按字面匹配", []string{"A.B"}, "a.b", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matcher := newFileSearchMatcher(tc.words, tc.ignoreCase)
			var scratch []byte
			if got := matcher.match([]byte(tc.data), 0, &scratch); got != tc.want {
				t.Fatalf("匹配位图 = %04b，预期 %04b", got, tc.want)
			}
		})
	}
}
