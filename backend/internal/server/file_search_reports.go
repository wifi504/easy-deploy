package server

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const fileSearchReportSection = "[search]\n"

const (
	searchReportPending = iota
	searchReportSucceeded
	searchReportCancelled
	searchReportFailed
)

var fileSearchReportName = regexp.MustCompile(`^search-[0-9]+\.txt$`)

type fileSearchReportMetadata struct {
	TaskID     string     `json:"taskId"`
	Owner      int64      `json:"owner"`
	Directory  string     `json:"directory"`
	Keywords   []string   `json:"keywords"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	State      int        `json:"state"`
	IgnoreCase bool       `json:"ignoreCase"`
	Skipped    int64      `json:"skipped"`
}

type fileSearchReportEntry struct {
	fileSearchReportMetadata
	Name string `json:"name"`
}

func fileSearchReportsDir(dataDir string) string {
	return filepath.Join(dataDir, "file-search-results")
}

func (m fileSearchReportMetadata) header() []byte {
	var header strings.Builder
	header.WriteString(fileSearchReportSection)
	directory, _ := json.Marshal(m.Directory)
	var finishedAt *time.Time
	if m.FinishedAt != nil {
		utc := m.FinishedAt.UTC()
		finishedAt = &utc
	}
	finished, _ := json.Marshal(finishedAt)
	fmt.Fprintf(&header, "taskId=%q\nowner=%d\ndirectory=%s\nstartedAt=%q\nfinishedAt=%32s\nstate=%d\nignoreCase=%t\nskipped=%20d\n",
		m.TaskID, m.Owner, directory, m.StartedAt.Format(time.RFC3339Nano), finished, m.State, m.IgnoreCase, m.Skipped)
	for _, keyword := range m.Keywords {
		encoded, _ := json.Marshal(keyword)
		fmt.Fprintf(&header, "keyword=%s\n", encoded)
	}
	header.WriteByte('\n')
	return []byte(header.String())
}

func openFileSearchReport(root *os.Root, name string, owner int64) (*os.File, fileSearchReportMetadata, error) {
	var metadata fileSearchReportMetadata
	if !fileSearchReportName.MatchString(name) {
		return nil, metadata, fs.ErrNotExist
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, metadata, fs.ErrNotExist
	}
	file, err := openManagedRegular(root, name, os.O_RDONLY)
	if err != nil {
		return nil, metadata, err
	}
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		file.Close()
		return nil, metadata, fs.ErrNotExist
	}
	metadata, offset, err := readFileSearchReportHeader(file)
	if err != nil || metadata.Owner != owner || metadata.State < searchReportSucceeded || metadata.State > searchReportFailed {
		file.Close()
		return nil, metadata, fs.ErrNotExist
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		file.Close()
		return nil, metadata, err
	}
	return file, metadata, nil
}

func readFileSearchReportHeader(file io.Reader) (metadata fileSearchReportMetadata, offset int64, err error) {
	reader := bufio.NewReader(io.LimitReader(file, 128<<10))
	line, err := reader.ReadString('\n')
	if err != nil || line != fileSearchReportSection {
		return metadata, 0, fs.ErrInvalid
	}
	offset = int64(len(line))
	fields := map[string]any{}
	keywords := []string{}
	for {
		line, err = reader.ReadString('\n')
		if err != nil {
			return metadata, 0, err
		}
		offset += int64(len(line))
		if line == "\n" {
			break
		}
		key, value, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "=")
		if !ok {
			return metadata, 0, fs.ErrInvalid
		}
		if key == "keyword" {
			var keyword string
			if err := json.Unmarshal([]byte(value), &keyword); err != nil {
				return metadata, 0, err
			}
			keywords = append(keywords, keyword)
		} else {
			fields[key] = json.RawMessage(value)
		}
	}
	fields["keywords"] = keywords
	data, err := json.Marshal(fields)
	if err != nil {
		return metadata, 0, err
	}
	err = json.Unmarshal(data, &metadata)
	return metadata, offset, err
}

func registerFileSearchReports(group *gin.RouterGroup, store *auth.Store) {
	directory := fileSearchReportsDir(store.DataDir())
	group.GET("/search-reports", func(c *gin.Context) {
		page, size, offset, ok := managementPage(c)
		if !ok {
			return
		}
		items := []fileSearchReportEntry{}
		root, err := os.OpenRoot(directory)
		if errors.Is(err, fs.ErrNotExist) {
			writeManagementPage(c, page, size, 0, items)
			return
		}
		if err != nil {
			writeFileError(c, err)
			return
		}
		defer root.Close()
		files, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			writeFileError(c, err)
			return
		}
		owner := c.MustGet("panelUser").(*auth.User).ID
		for _, entry := range files {
			if c.Request.Context().Err() != nil {
				return
			}
			file, metadata, err := openFileSearchReport(root, entry.Name(), owner)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				writeFileError(c, err)
				return
			}
			file.Close()
			items = append(items, fileSearchReportEntry{fileSearchReportMetadata: metadata, Name: entry.Name()})
		}
		slices.SortFunc(items, func(a, b fileSearchReportEntry) int {
			if order := b.StartedAt.Compare(a.StartedAt); order != 0 {
				return order
			}
			return cmp.Compare(a.Name, b.Name)
		})
		start := min(offset, len(items))
		writeManagementPage(c, page, size, len(items), items[start:min(start+size+1, len(items))])
	})

	handleReport := func(c *gin.Context) {
		root, err := os.OpenRoot(directory)
		if err != nil {
			writeFileError(c, err)
			return
		}
		defer root.Close()
		name := c.Param("name")
		file, metadata, err := openFileSearchReport(root, name, c.MustGet("panelUser").(*auth.User).ID)
		if err != nil {
			writeFileError(c, err)
			return
		}
		defer file.Close()
		if c.Request.Method == http.MethodDelete {
			if err := root.Remove(name); err != nil {
				writeFileError(c, err)
				return
			}
			c.Status(http.StatusNoContent)
			return
		}
		page, size, offset, ok := managementPage(c)
		if !ok {
			return
		}
		indexes := c.QueryArray("keywordIndex")
		if len(indexes) > len(metadata.Keywords) {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		filter := make([]string, 0, len(indexes))
		for _, value := range indexes {
			index, err := strconv.Atoi(value)
			if err != nil || index < 0 || index >= len(metadata.Keywords) {
				writeFileError(c, fs.ErrInvalid)
				return
			}
			filter = append(filter, metadata.Keywords[index])
		}
		rows := make([]fileSearchHit, 0, size+1)
		total, matched := 0, 0
		available := make(map[string]bool, len(metadata.Keywords))
		skipped := metadata.Skipped
		scanner := bufio.NewScanner(file)
		scanner.Buffer(make([]byte, 4096), 128<<10)
		for scanner.Scan() {
			if c.Request.Context().Err() != nil {
				return
			}
			var row fileSearchHit
			if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
				writeFileError(c, err)
				return
			}
			if row.SkipReason != "" {
				skipped++
				continue
			}
			matched++
			for _, word := range row.Keywords {
				available[word] = true
			}
			if slices.ContainsFunc(filter, func(word string) bool { return !slices.Contains(row.Keywords, word) }) {
				continue
			}
			if total >= offset && len(rows) <= size {
				rows = append(rows, row)
			}
			total++
		}
		if err := scanner.Err(); err != nil {
			writeFileError(c, err)
			return
		}
		result := managementPageResult(page, size, total, rows)
		result["skipped"] = skipped
		result["matched"] = matched
		keywords := make([]string, 0, len(available))
		for _, word := range metadata.Keywords {
			if available[word] {
				keywords = append(keywords, word)
				delete(available, word)
			}
		}
		result["matchedKeywords"] = keywords
		c.JSON(http.StatusOK, result)
	}
	group.GET("/search-reports/:name", handleReport)
	group.DELETE("/search-reports/:name", handleReport)
}
