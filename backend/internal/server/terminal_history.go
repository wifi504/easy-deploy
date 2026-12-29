package server

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	terminalHistoryLimit     = 1_000_000_000
	terminalHistoryBlock     = 16 << 10
	terminalFramesPerSegment = 64
)

type terminalHistory struct {
	mu     sync.Mutex
	dir    string
	next   int64
	size   int64
	limit  int64
	oldest int64
	buffer []byte
	err    error
	style  terminalStyle
	prefix []byte
}

type terminalHistoryPosition struct {
	Frame  int64 `json:"frame"`
	Offset int   `json:"offset"`
}

func (h *terminalHistory) append(data []byte) terminalHistoryPosition {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.buffer) == 0 {
		h.prefix = h.style.checkpoint()
	}
	h.buffer = append(h.buffer, data...)
	h.style.consume(data)
	position := terminalHistoryPosition{Frame: h.next, Offset: len(h.buffer)}
	if len(h.buffer) >= terminalHistoryBlock {
		h.flushLocked()
	}
	if h.err != nil {
		return terminalHistoryPosition{}
	}
	return position
}

func (h *terminalHistory) flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.flushLocked()
}

func (h *terminalHistory) flushLocked() {
	if len(h.buffer) == 0 {
		return
	}
	var compressed bytes.Buffer
	w, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	if len(h.prefix) != 0 {
		w.Extra = append([]byte{'E', 'D', byte(len(h.prefix)), byte(len(h.prefix) >> 8)}, h.prefix...)
	}
	_, _ = w.Write(h.buffer)
	_ = w.Close()
	h.buffer = h.buffer[:0]
	if err := h.writeFrame(compressed.Bytes()); err != nil {
		h.err = err
		return
	}
	h.next++
	h.size += int64(compressed.Len())
	for h.size > h.limit && terminalSegment(h.oldest) < terminalSegment(h.next-1) {
		path := h.segmentPath(terminalSegment(h.oldest))
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			h.oldest += terminalFramesPerSegment
			continue
		}
		if err != nil {
			h.err = err
			return
		}
		if err = os.Remove(path); err != nil {
			h.err = err
			return
		}
		_ = os.Remove(path + ".idx")
		h.oldest += terminalFramesPerSegment
		h.size -= info.Size()
	}
}

func terminalSegment(frame int64) int64 {
	return (frame-1)/terminalFramesPerSegment + 1
}

func (h *terminalHistory) segmentPath(index int64) string {
	return filepath.Join(h.dir, fmt.Sprintf("%020d.gz", index))
}

func (h *terminalHistory) writeFrame(data []byte) error {
	path := h.segmentPath(terminalSegment(h.next))
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	index, err := os.OpenFile(path+".idx", os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer index.Close()
	slot := (h.next - 1) % terminalFramesPerSegment
	var offset int64
	var entry [16]byte
	if slot > 0 {
		if _, err := index.ReadAt(entry[:], (slot-1)*16); err != nil {
			return err
		}
		offset = int64(binary.LittleEndian.Uint64(entry[8:]))
	}
	if _, err := file.WriteAt(data, offset); err != nil {
		return err
	}
	binary.LittleEndian.PutUint64(entry[:8], uint64(offset))
	binary.LittleEndian.PutUint64(entry[8:], uint64(offset)+uint64(len(data)))
	_, err = index.WriteAt(entry[:], slot*16)
	return err
}

func (h *terminalHistory) readFrame(frame int64) ([]byte, []byte, error) {
	path := h.segmentPath(terminalSegment(frame))
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	index, err := os.Open(path + ".idx")
	if err != nil {
		return nil, nil, err
	}
	defer index.Close()
	var entry [16]byte
	if _, err = index.ReadAt(entry[:], (frame-1)%terminalFramesPerSegment*16); err != nil {
		return nil, nil, err
	}
	start := int64(binary.LittleEndian.Uint64(entry[:8]))
	end := int64(binary.LittleEndian.Uint64(entry[8:]))
	if start < 0 || end <= start || end-start > (256<<10)+16384 {
		return nil, nil, fmt.Errorf("终端历史索引无效")
	}
	reader, err := gzip.NewReader(io.NewSectionReader(file, start, end-start))
	if err != nil {
		return nil, nil, err
	}
	defer reader.Close()
	var prefix []byte
	if extra := reader.Extra; len(extra) >= 4 && bytes.Equal(extra[:2], []byte("ED")) &&
		int(binary.LittleEndian.Uint16(extra[2:4])) == len(extra)-4 {
		prefix = extra[4:]
	}
	// 仍可读取更新前的 256 KiB 历史帧。
	data, err := io.ReadAll(io.LimitReader(reader, (256<<10)+8192))
	return data, prefix, err
}

type terminalHistoryPage struct {
	Data   []byte                   `json:"data"`
	Before int64                    `json:"before"`
	Gaps   bool                     `json:"gaps"`
	End    *terminalHistoryPosition `json:"end,omitempty"`
	Prefix []byte                   `json:"prefix,omitempty"`
}

type terminalHistoryFrames struct {
	First  int64    `json:"first"`
	Oldest int64    `json:"oldest"`
	Next   int64    `json:"next"`
	Frames [][]byte `json:"frames"`
	Gaps   bool     `json:"gaps"`
	Prefix []byte   `json:"prefix,omitempty"`
}

// frames 允许滚动视口重新读取已经退出浏览器内存的完整帧。
func (h *terminalHistory) frames(first int64, count int64) terminalHistoryFrames {
	h.mu.Lock()
	defer h.mu.Unlock()
	first = min(max(first, h.oldest), h.next)
	result := terminalHistoryFrames{
		First: first, Oldest: h.oldest, Next: h.next, Frames: make([][]byte, 0, count), Gaps: h.err != nil,
	}
	for frame := first; frame < h.next && frame-first < count; frame++ {
		data, prefix, err := h.readFrame(frame)
		if err != nil {
			result.Gaps = true
			break
		}
		result.Frames = append(result.Frames, data)
		if frame == first {
			result.Prefix = prefix
		}
	}
	return result
}

func terminalHistoryResponse(h *terminalHistory, query url.Values) (int, any) {
	if query.Has("startFrame") || query.Has("frames") {
		start, startErr := strconv.ParseInt(query.Get("startFrame"), 10, 64)
		count, countErr := strconv.ParseInt(query.Get("frames"), 10, 64)
		if startErr != nil || countErr != nil || start < 1 || count < 1 || count > 16 ||
			query.Has("before") || query.Has("endFrame") || query.Has("endOffset") {
			return http.StatusBadRequest, nil
		}
		return http.StatusOK, h.frames(start, count)
	}
	if query.Has("endFrame") || query.Has("endOffset") {
		frame, frameErr := strconv.ParseInt(query.Get("endFrame"), 10, 64)
		offset, offsetErr := strconv.Atoi(query.Get("endOffset"))
		if query.Has("before") || frameErr != nil || offsetErr != nil || frame < 1 || offset < 0 {
			return http.StatusBadRequest, nil
		}
		page, ok := h.pageAt(terminalHistoryPosition{Frame: frame, Offset: offset})
		if !ok {
			return http.StatusConflict, nil
		}
		return http.StatusOK, page
	}
	var before int64
	if query.Has("before") {
		var err error
		before, err = strconv.ParseInt(query.Get("before"), 10, 64)
		if err != nil || before < 1 {
			return http.StatusBadRequest, nil
		}
	}
	return http.StatusOK, h.page(before)
}

func (h *terminalHistory) page(before int64) terminalHistoryPage {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := terminalHistoryPage{Gaps: h.err != nil}
	if before <= 0 || before > h.next {
		before = h.next
		result.Data = bytes.Clone(h.buffer)
		result.Prefix = bytes.Clone(h.prefix)
		if h.err == nil {
			result.End = &terminalHistoryPosition{Frame: h.next, Offset: len(h.buffer)}
		}
	}
	for i := before - 1; i >= h.oldest; i-- {
		data, prefix, err := h.readFrame(i)
		if err != nil {
			result.Gaps = true
			break
		}
		result.Data = append(data, result.Data...)
		result.Prefix = prefix
		if i > h.oldest {
			result.Before = i
		}
		break
	}
	return result
}

// pageAt 从已发送给浏览器的字节位置开始向前读取。
func (h *terminalHistory) pageAt(position terminalHistoryPosition) (terminalHistoryPage, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if position.Frame < h.oldest || position.Frame > h.next || position.Offset < 0 || h.err != nil {
		return terminalHistoryPage{}, false
	}
	result := terminalHistoryPage{}
	frame := position.Frame
	if position.Offset == 0 {
		frame--
		if frame < h.oldest {
			return result, true
		}
	}
	var data []byte
	if frame == h.next {
		data = h.buffer
		result.Prefix = bytes.Clone(h.prefix)
	} else {
		var err error
		data, result.Prefix, err = h.readFrame(frame)
		if err != nil {
			return terminalHistoryPage{}, false
		}
	}
	if position.Offset != 0 {
		if position.Offset > len(data) {
			return terminalHistoryPage{}, false
		}
		data = data[:position.Offset]
	}
	result.Data = bytes.Clone(data)
	if frame > h.oldest {
		result.Before = frame
	}
	return result, true
}

func openTerminalHistory(dir string) (*terminalHistory, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	h := &terminalHistory{dir: dir, next: 1, oldest: 1, limit: terminalHistoryLimit}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".gz") || !entry.Type().IsRegular() {
			continue
		}
		index, err := strconv.ParseInt(strings.TrimSuffix(entry.Name(), ".gz"), 10, 64)
		if err != nil || index <= 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		indexFile, err := os.Stat(filepath.Join(dir, entry.Name()+".idx"))
		if err != nil || indexFile.Size() < 16 {
			continue
		}
		firstFrame := (index-1)*terminalFramesPerSegment + 1
		if h.size == 0 {
			h.oldest = firstFrame
		}
		h.size += info.Size()
		h.next = firstFrame + min(indexFile.Size()/16, terminalFramesPerSegment)
	}
	return h, nil
}

func writeTerminalFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".terminal-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

func (s *terminalSession) save() error {
	data, err := json.Marshal(s.summary())
	if err != nil {
		return err
	}
	return writeTerminalFile(filepath.Join(s.history.dir, "session.json"), data)
}
