package server

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/gin-gonic/gin"
)

const (
	maxTextPageBytes = 128 << 10
	maxTextPageLines = 200
	maxTextLineBytes = 16 << 10
)

type managedTextLine struct {
	Cursor  string `json:"cursor"`
	Message string `json:"message"`
}

type managedTextPage struct {
	Entries []managedTextLine `json:"entries"`
	Before  string            `json:"before,omitempty"`
}

func managedTextHeadEncoding(file io.ReaderAt) (string, error) {
	head := make([]byte, 4096)
	n, err := file.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	// 文件头可能正好截在多字节字符中间。
	for trim := 0; trim <= 3 && n-trim >= 16; trim++ {
		if _, encoding, ok := managedText(head[:n-trim]); ok {
			return encoding, nil
		}
	}
	return "", nil
}

func (m *fileManager) serveManagedTextLines(c *gin.Context) {
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	file, info, err := openRegularFile(root, name)
	if err != nil {
		writeFileError(c, err)
		return
	}
	defer file.Close()
	encoding, err := managedTextHeadEncoding(file)
	if err != nil {
		writeFileError(c, err)
		return
	}
	if encoding == "" {
		writeFileError(c, errFileType)
		return
	}
	end := info.Size()
	if before := c.Query("before"); before != "" {
		end, err = strconv.ParseInt(before, 10, 64)
		if err != nil || end < 0 || end > info.Size() {
			writeFileError(c, fs.ErrInvalid)
			return
		}
	}
	page, err := readManagedTextPage(file, end, encoding)
	if err != nil {
		writeFileError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func readManagedTextPage(file io.ReaderAt, end int64, encoding string) (managedTextPage, error) {
	page := managedTextPage{Entries: []managedTextLine{}}
	var dataStart int64
	width := 1
	var order binary.ByteOrder
	switch encoding {
	case "utf8bom":
		dataStart = 3
	case "utf16le", "utf16be":
		dataStart, width = 2, 2
		order = binary.LittleEndian
		if encoding == "utf16be" {
			order = binary.BigEndian
		}
		end -= end % 2
	}
	if end <= dataStart {
		return page, nil
	}
	start := max(dataStart, end-maxTextPageBytes)
	data := make([]byte, int(end-start))
	if _, err := file.ReadAt(data, start); err != nil {
		return page, err
	}
	starts := []int{0}
	lastEnd := len(data)
	for offset := 0; offset < len(data); offset += width {
		newline := data[offset] == '\n'
		if order != nil {
			newline = order.Uint16(data[offset:]) == '\n'
		}
		if newline {
			if offset+width == len(data) {
				lastEnd = offset
			} else {
				starts = append(starts, offset+width)
			}
		}
	}
	first := max(0, len(starts)-maxTextPageLines)
	if first == 0 && start > dataStart && len(starts) > 1 {
		// 第一行可能不完整，留给上一个读取窗口。
		first++
	}
	if before := start + int64(starts[first]); before > dataStart {
		page.Before = strconv.FormatInt(before, 10)
	}
	for index := first; index < len(starts); index++ {
		from, to := starts[index], lastEnd
		if index+1 < len(starts) {
			to = starts[index+1] - width
		}
		truncated := to-from > maxTextLineBytes
		line := data[from:min(to, from+maxTextLineBytes)]
		var text string
		if order == nil {
			text = strings.ToValidUTF8(string(line), "�")
		} else {
			units := make([]uint16, len(line)/2)
			for index := range units {
				units[index] = order.Uint16(line[2*index:])
			}
			text = string(utf16.Decode(units))
		}
		text = strings.TrimSuffix(text, "\r")
		if truncated {
			text += " …（本行过长，已截断）"
		}
		page.Entries = append(page.Entries, managedTextLine{
			Cursor:  strconv.FormatInt(start+int64(from), 10),
			Message: text,
		})
	}
	return page, nil
}
