package server

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func TestManagedTextPagesKeepLineBoundaries(t *testing.T) {
	for _, encoding := range []string{"utf8", "utf8bom", "utf16le", "utf16be"} {
		data := encodeManagedText(strings.Repeat("日志\r\n", maxTextPageLines)+"最后一行", encoding)
		file := bytes.NewReader(data)
		detected, err := managedTextHeadEncoding(file)
		if err != nil || detected != encoding {
			t.Fatalf("编码 %s：%s, %v", encoding, detected, err)
		}
		last, err := readManagedTextPage(file, int64(len(data)), encoding)
		if err != nil || len(last.Entries) != maxTextPageLines || last.Entries[len(last.Entries)-1].Message != "最后一行" {
			t.Fatalf("编码 %s 的最后一页无效：%v", encoding, err)
		}
		before, err := strconv.ParseInt(last.Before, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		first, err := readManagedTextPage(file, before, encoding)
		if err != nil || first.Before != "" || len(first.Entries) != 1 || first.Entries[0].Message != "日志" {
			t.Fatalf("编码 %s 的第一页无效：%+v, %v", encoding, first, err)
		}
	}
}

type sizedLogReader struct {
	readBytes int
	lastStart int64
}

func (reader *sizedLogReader) ReadAt(data []byte, offset int64) (int, error) {
	const line = "nginx access log\n"
	reader.readBytes += len(data)
	reader.lastStart = offset
	for index := range data {
		data[index] = line[(offset+int64(index))%int64(len(line))]
	}
	return len(data), nil
}

func TestManagedTextPageReadsBoundedWindow(t *testing.T) {
	file := &sizedLogReader{}
	const size = 300 << 20
	page, err := readManagedTextPage(file, size, "utf8")
	if err != nil || len(page.Entries) != maxTextPageLines || page.Before == "" {
		t.Fatalf("读取末尾页失败：%v", err)
	}
	if file.readBytes != maxTextPageBytes || file.lastStart != size-maxTextPageBytes {
		t.Fatalf("读取范围过大：起点 %d，字节数 %d", file.lastStart, file.readBytes)
	}
}
