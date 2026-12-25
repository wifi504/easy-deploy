package server

import (
	"bytes"
	"unicode"
	"unicode/utf8"
)

type fileSearchMatcher struct {
	words      [][]byte
	ignoreCase bool
	overlap    int
	all        uint32
	classes    [256]int
	stride     int
	next       []uint16
	outputs    []uint32
}

func newFileSearchMatcher(words []string, ignoreCase bool) *fileSearchMatcher {
	m := &fileSearchMatcher{ignoreCase: ignoreCase, all: uint32(uint64(1)<<uint(len(words)) - 1)}
	maxStates := 1
	for _, word := range words {
		pattern := []byte(word)
		maxWidth := len(pattern)
		if ignoreCase {
			pattern = foldSearchText(nil, pattern)
			maxWidth = utf8.RuneCountInString(word)*utf8.UTFMax + utf8.UTFMax - 1
		}
		m.words = append(m.words, pattern)
		m.overlap = max(m.overlap, maxWidth-1)
		maxStates += len(pattern)
		for _, b := range pattern {
			if m.classes[b] == 0 {
				m.stride++
				m.classes[b] = m.stride
			}
		}
	}
	m.stride++
	// 单词用标准库的字节搜索。限制状态表大小，避免极端词组占用过多内存。
	if len(words) < 2 || maxStates*m.stride > 1<<20 {
		return m
	}

	m.next = make([]uint16, m.stride, maxStates*m.stride)
	m.outputs = make([]uint32, 1, maxStates)
	for index, word := range m.words {
		state := 0
		for _, b := range word {
			edge := state*m.stride + m.classes[b]
			if m.next[edge] == 0 {
				m.next[edge] = uint16(len(m.outputs))
				m.outputs = append(m.outputs, 0)
				m.next = append(m.next, make([]uint16, m.stride)...)
			}
			state = int(m.next[edge])
		}
		m.outputs[state] |= uint32(1) << uint(index)
	}

	// 按层构建失败转移，扫描时每个字节只需一次查表。
	fail := make([]uint16, len(m.outputs))
	queue := make([]uint16, 0, len(m.outputs))
	for _, child := range m.next[:m.stride] {
		if child != 0 {
			queue = append(queue, child)
		}
	}
	for i := 0; i < len(queue); i++ {
		state := queue[i]
		fallback := fail[state]
		for class := 1; class < m.stride; class++ {
			edge := int(state)*m.stride + class
			next := m.next[int(fallback)*m.stride+class]
			if child := m.next[edge]; child != 0 {
				fail[child] = next
				m.outputs[child] |= m.outputs[next]
				queue = append(queue, child)
			} else {
				m.next[edge] = next
			}
		}
	}
	return m
}

func completeSearchRunes(data []byte) []byte {
	for i := len(data) - 1; i >= max(0, len(data)-utf8.UTFMax); i-- {
		if utf8.RuneStart(data[i]) {
			if !utf8.FullRune(data[i:]) {
				return data[:i]
			}
			break
		}
	}
	return data
}

func (m *fileSearchMatcher) match(data []byte, found uint32, scratch *[]byte) uint32 {
	if m.ignoreCase {
		*scratch = foldSearchText((*scratch)[:0], data)
		data = *scratch
	}
	if m.next == nil {
		for i, word := range m.words {
			bit := uint32(1) << uint(i)
			if found&bit == 0 && bytes.Contains(data, word) {
				found |= bit
			}
		}
		return found
	}
	state := uint16(0)
	for _, b := range data {
		state = m.next[int(state)*m.stride+m.classes[b]]
		found |= m.outputs[state]
		if found == m.all {
			break
		}
	}
	return found
}

func foldSearchText(dst, data []byte) []byte {
	for len(data) > 0 {
		b := data[0]
		if b < utf8.RuneSelf {
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			dst = append(dst, b)
			data = data[1:]
			continue
		}
		r, width := utf8.DecodeRune(data)
		canonical := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			canonical = min(canonical, next)
		}
		if canonical >= 'A' && canonical <= 'Z' {
			canonical += 'a' - 'A'
		}
		dst = utf8.AppendRune(dst, canonical)
		data = data[width:]
	}
	return dst
}
