package systemservice

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

type LogEntry struct {
	Cursor   string `json:"cursor"`
	Time     int64  `json:"time"`
	Priority string `json:"priority"`
	Message  string `json:"message"`
}

func ValidCursor(cursor string) bool {
	if len(cursor) > 1024 {
		return false
	}
	for _, c := range cursor {
		if c <= 32 || c >= 127 {
			return false
		}
	}
	return true
}

func Follow(ctx context.Context, name, cursor string, entries chan<- LogEntry) error {
	args := []string{"--no-pager", "--output=json", "--follow", "--unit=" + name}
	if cursor == "" {
		args = append(args, "--lines=100")
	} else {
		args = append(args, "--lines=all", "--after-cursor="+cursor)
	}
	cmd := command(ctx, "journalctl", args...)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	for scanner.Scan() {
		entry, ok := parseLog(scanner.Bytes())
		if !ok {
			continue
		}
		select {
		case entries <- entry:
		case <-ctx.Done():
			_ = cmd.Wait()
			return ctx.Err()
		}
	}
	if err := scanner.Err(); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("读取日志失败：%w", err)
	}
	return cmd.Wait()
}

func OlderLogs(ctx context.Context, name, before string) ([]LogEntry, bool, error) {
	const pageSize = 100
	raw, err := command(ctx, "journalctl", "--no-pager", "--output=json", "--output-fields=MESSAGE,PRIORITY",
		"--unit="+name, "--reverse", "--cursor="+before, "--lines="+strconv.Itoa(pageSize+2)).Output()
	if err != nil {
		return nil, false, err
	}
	items := make([]LogEntry, 0, pageSize+1)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 4096), 256*1024)
	for scanner.Scan() {
		entry, ok := parseLog(scanner.Bytes())
		if ok && entry.Cursor != before {
			items = append(items, entry)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(items) > pageSize
	items = items[:min(len(items), pageSize)]
	slices.Reverse(items)
	return items, hasMore, nil
}

func parseLog(line []byte) (LogEntry, bool) {
	var raw struct {
		Cursor    string          `json:"__CURSOR"`
		Timestamp string          `json:"__REALTIME_TIMESTAMP"`
		Priority  string          `json:"PRIORITY"`
		Message   json.RawMessage `json:"MESSAGE"`
	}
	if json.Unmarshal(line, &raw) != nil || raw.Cursor == "" || !ValidCursor(raw.Cursor) {
		return LogEntry{}, false
	}
	var msg string
	if json.Unmarshal(raw.Message, &msg) != nil || string(raw.Message) == "null" {
		msg = "此日志条目过长或包含二进制内容。"
	}
	micro, _ := strconv.ParseInt(raw.Timestamp, 10, 64)
	return LogEntry{Cursor: raw.Cursor, Time: micro / 1000, Priority: raw.Priority, Message: msg}, true
}
