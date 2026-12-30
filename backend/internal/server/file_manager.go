package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const (
	maxEditableFile = 2 << 20
)

var (
	errFileConflict = errors.New("文件已变化或目标已存在")
	errFileReadOnly = errors.New("当前文件没有写入权限，可开启强制写入后重试")
	errFileType     = errors.New("此文件类型不支持该操作")
	errFileSize     = errors.New("文件超过此操作允许的大小")
	errLinkLoop     = errors.New("符号链接层级过多或存在循环")
	errDirNotEmpty  = errors.New("目录不为空，请先删除目录中的内容或使用强制删除")
)

type managedFile struct {
	Name           string    `json:"name"`
	Kind           string    `json:"kind"`
	Size           int64     `json:"size"`
	Modified       time.Time `json:"modified"`
	LinkTarget     string    `json:"linkTarget,omitempty"`
	LinkTargetKind string    `json:"linkTargetKind,omitempty"`
}

type fileManager struct {
	base      string
	mutations sync.Mutex
}

func registerFileManager(api *gin.RouterGroup, store *auth.Store) {
	group := api.Group("/files", requirePanelUser(store))
	manager := &fileManager{base: string(filepath.Separator)}
	manager.registerFileShortcuts(group, store)
	manager.registerFileTransfers(group, store)
	group.GET("/list", manager.serveFileDirectory)
	group.GET("/resolve-link", manager.resolveFileLink)
	group.GET("/resolve-path", manager.resolveFilePath)
	group.GET("/inspect", manager.inspectManagedFile)
	group.GET("/text-lines", manager.serveManagedTextLines)
	group.GET("/details", manager.serveFileDetails)
	group.GET("/size", manager.serveDirectorySize)
	group.POST("/delete-tasks", enqueueFileDeleteTask(store))
	group.POST("/batch-tasks", enqueueFileBatchTask(store))
	group.GET("/archive-capabilities", serveArchiveCapabilities)
	group.POST("/archive-tasks", enqueueArchiveTask(store))
	group.POST("/search-tasks", enqueueFileSearch(store))
	registerFileSearchReports(group, store)
	group.PATCH("/permissions", manager.changeFilePermissions)
	group.GET("/content", manager.serveManagedFile)
	group.POST("/upload", func(c *gin.Context) {
		manager.mutations.Lock()
		defer manager.mutations.Unlock()
		manager.uploadManagedFile(c)
	})
	group.POST("/change", func(c *gin.Context) {
		manager.mutations.Lock()
		defer manager.mutations.Unlock()
		manager.changeManagedFile(c)
	})
}

func (m *fileManager) serveDirectorySize(c *gin.Context) {
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	info, err := regularOrDirectory(root, name)
	if err == nil && !info.IsDir() {
		err = errFileType
	}
	if err != nil {
		writeFileError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	var size int64
	err = fs.WalkDir(root.FS(), filepath.ToSlash(name), func(location string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := managedPath("/" + location); errors.Is(err, fs.ErrPermission) {
			return fs.SkipDir
		}
		if entry.Type().IsRegular() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			size += info.Size()
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "无法计算目录大小：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"size": size})
}

func (m *fileManager) changeFilePermissions(c *gin.Context) {
	var input struct {
		Owner, Group, Mode string
		Recursive          bool
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
		writeFileError(c, fs.ErrInvalid)
		return
	}
	mode, err := strconv.ParseUint(input.Mode, 8, 12)
	if err != nil || len(input.Mode) < 3 || len(input.Mode) > 4 || strings.Trim(input.Mode, "01234567") != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入 3 或 4 位八进制权限"})
		return
	}
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	if name == "." {
		writeFileError(c, fs.ErrInvalid)
		return
	}
	m.mutations.Lock()
	defer m.mutations.Unlock()
	if err := applyManagedPermissions(c.Request.Context(), root, name, input.Owner, input.Group, uint32(mode), input.Recursive); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

func (m *fileManager) serveFileDetails(c *gin.Context) {
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	if err := checkManagedParent(root, name); err != nil {
		writeFileError(c, err)
		return
	}
	info, err := root.Lstat(name)
	if err != nil {
		writeFileError(c, err)
		return
	}
	mode := uint32(info.Mode().Perm())
	for flag, bit := range map[fs.FileMode]uint32{os.ModeSetuid: 0o4000, os.ModeSetgid: 0o2000, os.ModeSticky: 0o1000} {
		if info.Mode()&flag != 0 {
			mode |= bit
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"size": info.Size(), "modified": info.ModTime(), "mode": mode, "ownership": managedFileOwnership(info),
	})
}

func managedPath(value string) (string, error) {
	if !strings.HasPrefix(value, "/") || len(value) > 4096 || strings.ContainsAny(value, "\\\x00") {
		return "", fs.ErrInvalid
	}
	for part := range strings.SplitSeq(value, "/") {
		if part == "." || part == ".." {
			return "", fs.ErrInvalid
		}
	}
	name := strings.TrimPrefix(path.Clean(value), "/")
	if name == "" {
		return ".", nil
	}
	first, _, _ := strings.Cut(name, "/")
	if first == "dev" || first == "proc" || first == "sys" {
		return "", fs.ErrPermission
	}
	return filepath.FromSlash(name), nil
}

func (m *fileManager) managedRoot(c *gin.Context) (*os.Root, string, bool) {
	name, err := managedPath(c.DefaultQuery("path", "/"))
	if err != nil {
		writeFileError(c, err)
		return nil, "", false
	}
	root, err := os.OpenRoot(m.base)
	if err != nil {
		writeFileError(c, err)
		return nil, "", false
	}
	return root, name, true
}

func regularOrDirectory(root *os.Root, name string) (fs.FileInfo, error) {
	if name == "." {
		return root.Stat(".")
	}
	current := "."
	parts := strings.Split(filepath.ToSlash(name), "/")
	for index, part := range parts {
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if err != nil {
			return nil, err
		}
		if index == len(parts)-1 {
			if info.IsDir() || info.Mode().IsRegular() {
				return info, nil
			}
			return nil, errFileType
		}
		if !info.IsDir() {
			return nil, errFileType
		}
	}
	return nil, fs.ErrInvalid
}

func (m *fileManager) resolveFileLink(c *gin.Context) {
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	if err := checkManagedParent(root, name); err != nil {
		writeFileError(c, err)
		return
	}
	target, err := managedLinkTarget(root, name)
	writeResolvedFilePath(c, root, target, err)
}

func (m *fileManager) resolveFilePath(c *gin.Context) {
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	target, err := walkManagedLinks(root, "/", filepath.ToSlash(name), 0)
	writeResolvedFilePath(c, root, target, err)
}

func writeResolvedFilePath(c *gin.Context, root *os.Root, target string, err error) {
	if err != nil {
		writeFileError(c, err)
		return
	}
	info, err := regularOrDirectory(root, target)
	if err != nil {
		writeFileError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"path": path.Join("/", filepath.ToSlash(target)), "directory": info.IsDir()})
}

func managedLinkTarget(root *os.Root, name string) (string, error) {
	target, err := root.Readlink(name)
	if err != nil {
		return "", err
	}
	return walkManagedLinks(root, path.Join("/", path.Dir(filepath.ToSlash(name))), target, 1)
}

func walkManagedLinks(root *os.Root, location, target string, links int) (string, error) {
	for links <= 40 {
		if strings.HasPrefix(target, "/") {
			location = "/"
		}
		for target != "" {
			part, rest, _ := strings.Cut(target, "/")
			target = rest
			switch part {
			case "", ".":
				continue
			case "..":
				location = path.Dir(location)
				continue
			}
			candidate := path.Join(location, part)
			relative, err := managedPath(candidate)
			if err != nil {
				return "", err
			}
			info, err := root.Lstat(relative)
			if err != nil {
				return "", err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				destination, err := root.Readlink(relative)
				if err != nil {
					return "", err
				}
				if target != "" {
					destination += "/" + target
				}
				target = destination
				links++
				break
			}
			if target != "" && !info.IsDir() {
				return "", errFileType
			}
			location = candidate
		}
		if target == "" {
			return managedPath(location)
		}
	}
	return "", errLinkLoop
}

func (m *fileManager) serveFileDirectory(c *gin.Context) {
	page, size, offset, ok := managementPage(c)
	if !ok {
		return
	}
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	info, err := regularOrDirectory(root, name)
	if err == nil && !info.IsDir() {
		err = errFileType
	}
	if err != nil {
		writeFileError(c, err)
		return
	}
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(name))
	if err != nil {
		writeFileError(c, err)
		return
	}
	if name == "." {
		entries = slices.DeleteFunc(entries, func(entry fs.DirEntry) bool {
			return entry.Name() == "dev" || entry.Name() == "proc" || entry.Name() == "sys"
		})
	}
	if c.Query("directoriesOnly") == "true" {
		entries = slices.DeleteFunc(entries, func(entry fs.DirEntry) bool { return !entry.IsDir() })
	}
	nameSort := c.DefaultQuery("nameSort", "asc")
	typeSort := c.DefaultQuery("typeSort", "asc")
	if !validFileSort(nameSort) || !validFileSort(typeSort) {
		writeFileError(c, fs.ErrInvalid)
		return
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int {
		if typeSort != "none" {
			order := cmp.Compare(fileTypeRank(a.Type()), fileTypeRank(b.Type()))
			if order != 0 {
				if typeSort == "desc" {
					return -order
				}
				return order
			}
		}
		order := strings.Compare(a.Name(), b.Name())
		if nameSort == "desc" {
			return -order
		}
		// 名称排序关闭时仍使用名称打破并列，保证分页顺序稳定。
		return order
	})
	if focus := c.Query("focus"); focus != "" {
		if index := slices.IndexFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == focus }); index >= 0 {
			page = index/size + 1
			offset = (page - 1) * size
		}
	}
	start := min(offset, len(entries))
	items := make([]managedFile, 0, size+1)
	for _, entry := range entries[start:min(start+size+1, len(entries))] {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		kind := "special"
		var linkTarget, linkTargetKind string
		switch {
		case info.IsDir():
			kind = "directory"
		case info.Mode().IsRegular():
			kind = "file"
		case info.Mode()&os.ModeSymlink != 0:
			kind = "symlink"
			if target, err := root.Readlink(filepath.Join(name, entry.Name())); err == nil {
				target = filepath.ToSlash(target)
				if path.IsAbs(target) {
					linkTarget = path.Clean(target)
				} else {
					linkTarget = path.Join("/", filepath.ToSlash(name), target)
				}
				if resolved, err := managedLinkTarget(root, filepath.Join(name, entry.Name())); err == nil {
					if targetInfo, err := regularOrDirectory(root, resolved); err == nil {
						linkTargetKind = "file"
						if targetInfo.IsDir() {
							linkTargetKind = "directory"
						}
					} else if errors.Is(err, fs.ErrNotExist) {
						linkTargetKind = "invalid"
					}
				} else if errors.Is(err, fs.ErrNotExist) {
					linkTargetKind = "invalid"
				}
			}
		}
		items = append(items, managedFile{Name: entry.Name(), Kind: kind, Size: info.Size(), Modified: info.ModTime(), LinkTarget: linkTarget, LinkTargetKind: linkTargetKind})
	}
	writeManagementPage(c, page, size, len(entries), items)
}

func validFileSort(order string) bool {
	return order == "asc" || order == "desc" || order == "none"
}

func fileTypeRank(mode fs.FileMode) int {
	switch {
	case mode.IsDir():
		return 0
	case mode.IsRegular():
		return 1
	case mode&fs.ModeSymlink != 0:
		return 2
	default:
		return 3
	}
}

func openRegularFile(root *os.Root, name string) (*os.File, fs.FileInfo, error) {
	info, err := regularOrDirectory(root, name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errFileType
	}
	file, err := openManagedRegular(root, name, os.O_RDONLY)
	if err != nil {
		return nil, nil, err
	}
	actual, err := file.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		file.Close()
		return nil, nil, errFileConflict
	}
	return file, actual, nil
}

func readEditableFile(file io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxEditableFile+1))
	if err == nil && len(data) > maxEditableFile {
		err = errFileSize
	}
	return data, err
}

func managedText(data []byte) (text, encoding string, ok bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}), bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		encoding = "utf16le"
		var order binary.ByteOrder = binary.LittleEndian
		if data[0] == 0xfe {
			encoding, order = "utf16be", binary.BigEndian
		}
		if len(data)%2 != 0 {
			return "", "", false
		}
		units := make([]uint16, (len(data)-2)/2)
		for i := range units {
			units[i] = order.Uint16(data[2+i*2:])
		}
		runes := utf16.Decode(units)
		if !slices.Equal(utf16.Encode(runes), units) {
			return "", "", false
		}
		text = string(runes)
	default:
		encoding = "utf8"
		if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
			encoding, data = "utf8bom", data[3:]
		}
		if !utf8.Valid(data) {
			return "", "", false
		}
		text = string(data)
	}
	for _, r := range text {
		if unicode.IsControl(r) && !strings.ContainsRune("\t\r\n\f", r) {
			return "", "", false
		}
	}
	return text, encoding, true
}

func encodeManagedText(text, encoding string) []byte {
	switch encoding {
	case "utf16le", "utf16be":
		units := utf16.Encode([]rune(text))
		data := make([]byte, 2+len(units)*2)
		var order binary.ByteOrder = binary.LittleEndian
		if encoding == "utf16be" {
			order = binary.BigEndian
		}
		order.PutUint16(data, 0xfeff)
		for i, unit := range units {
			order.PutUint16(data[2+i*2:], unit)
		}
		return data
	case "utf8bom":
		return append([]byte{0xef, 0xbb, 0xbf}, text...)
	default:
		return []byte(text)
	}
}

func mediaContentType(head []byte) string {
	mimeType := http.DetectContentType(head)
	switch mimeType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp", "image/x-icon", "video/mp4", "video/webm":
		return mimeType
	}
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "avif", "avis":
			return "image/avif"
		case "qt  ":
			return "video/quicktime"
		}
	}
	if bytes.HasPrefix(head, []byte("OggS")) && bytes.Contains(head, []byte("theora")) {
		return "video/ogg"
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(head, []byte{0xef, 0xbb, 0xbf}))
	if bytes.HasPrefix(trimmed, []byte("<")) {
		decoder := xml.NewDecoder(bytes.NewReader(trimmed))
		for {
			token, err := decoder.Token()
			if err != nil {
				break
			}
			if element, ok := token.(xml.StartElement); ok {
				if element.Name.Local == "svg" && (element.Name.Space == "" || element.Name.Space == "http://www.w3.org/2000/svg") {
					return "image/svg+xml"
				}
				break
			}
		}
	}
	return ""
}

var previewMediaTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jpe": "image/jpeg",
	".gif": "image/gif", ".webp": "image/webp", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".avif": "image/avif", ".svg": "image/svg+xml",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm",
	".mov": "video/quicktime", ".ogv": "video/ogg", ".ogg": "video/ogg",
}

func readMediaHeader(file *os.File, name string) (string, error) {
	expected := previewMediaTypes[strings.ToLower(filepath.Ext(name))]
	if expected == "" {
		return "", nil
	}
	header := make([]byte, 4096)
	n, err := file.ReadAt(header, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if mediaContentType(header[:n]) == expected {
		return expected, nil
	}
	return "", nil
}

func fileVersion(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (m *fileManager) inspectManagedFile(c *gin.Context) {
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
	contentType, err := readMediaHeader(file, name)
	if err != nil {
		writeFileError(c, err)
		return
	}
	if contentType != "" {
		kind, _, _ := strings.Cut(contentType, "/")
		c.JSON(http.StatusOK, gin.H{"kind": kind, "contentType": contentType})
		return
	}
	if info.Size() <= maxEditableFile {
		data, err := readEditableFile(file)
		if err != nil {
			writeFileError(c, err)
			return
		}
		if text, encoding, ok := managedText(data); ok {
			c.JSON(http.StatusOK, gin.H{"kind": "text", "text": text, "encoding": encoding, "version": fileVersion(data)})
			return
		}
	} else if encoding, err := managedTextHeadEncoding(file); err != nil {
		writeFileError(c, err)
		return
	} else if encoding != "" {
		c.JSON(http.StatusOK, gin.H{"kind": "text-lines"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"kind": "binary"})
}

func (m *fileManager) serveManagedFile(c *gin.Context) {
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
	contentType, disposition := "application/octet-stream", "attachment"
	if c.Query("preview") == "true" {
		contentType, err = readMediaHeader(file, name)
		if err != nil || contentType == "" {
			writeFileError(c, errFileType)
			return
		}
		disposition = "inline"
	}
	c.Header("Content-Type", contentType)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filepath.Base(name)}))
	http.ServeContent(c.Writer, c.Request, filepath.Base(name), info.ModTime(), file)
}

func (m *fileManager) uploadManagedFile(c *gin.Context) {
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	err := createManagedFile(root, name, c.Request.Body)
	if err != nil {
		writeFileError(c, err)
		return
	}
	c.Status(http.StatusCreated)
}

func createManagedFile(root *os.Root, name string, source io.Reader) error {
	parent, err := regularOrDirectory(root, filepath.Dir(name))
	if err != nil {
		return err
	}
	if name == "." || !parent.IsDir() {
		return fs.ErrInvalid
	}
	if _, err := root.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fs.ErrExist
	}
	temporary := filepath.Join(filepath.Dir(name), ".easy-deploy-upload-"+rand.Text())
	file, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	_, writeErr := io.Copy(file, source)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return renameManagedNoReplace(root, temporary, name)
}

func (m *fileManager) changeManagedFile(c *gin.Context) {
	var input struct {
		Action, Destination, Text, Version string
		ForceWrite                         bool `json:"forceWrite"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxEditableFile*6+8192)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
		writeFileError(c, fs.ErrInvalid)
		return
	}
	root, name, ok := m.managedRoot(c)
	if !ok {
		return
	}
	defer root.Close()
	if name == "." {
		writeFileError(c, fs.ErrInvalid)
		return
	}
	var err error
	switch input.Action {
	case "mkdir", "upload-directory":
		err = checkManagedParent(root, name)
		if err == nil {
			err = root.Mkdir(name, 0o755)
		}
		if input.Action == "upload-directory" && errors.Is(err, fs.ErrExist) {
			var info fs.FileInfo
			info, err = regularOrDirectory(root, name)
			if err == nil && !info.IsDir() {
				err = fs.ErrExist
			}
		}
	case "create":
		err = createManagedFile(root, name, strings.NewReader(""))
	case "save":
		var version string
		version, err = saveManagedText(root, name, input.Text, input.Version, input.ForceWrite)
		if err == nil {
			c.Header("X-File-Version", version)
		}
	case "rename", "copy":
		err = relocateManagedFile(root, name, input.Destination, input.Action == "copy")
	case "paste-copy", "paste-move":
		err = pasteManagedEntry(c.Request.Context(), root, name, input.Destination, input.Action == "paste-copy")
	case "delete":
		err = removeManagedEntry(root, name)
	default:
		err = fs.ErrInvalid
	}
	if err != nil {
		writeFileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func removeManagedEntry(root *os.Root, name string) error {
	if err := checkManagedParent(root, name); err != nil {
		return err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0 {
		return errFileType
	}
	err = root.Remove(name)
	if info.IsDir() && (errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, fs.ErrExist)) {
		return errDirNotEmpty
	}
	return err
}

const fileDeleteTaskKind = "file-force-delete"

type fileDeleteTaskInput struct {
	Paths []string `json:"paths"`
}

func enqueueFileDeleteTask(store *auth.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var input fileDeleteTaskInput
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil || len(input.Paths) == 0 || len(input.Paths) > 1000 {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		paths := make([]string, 0, len(input.Paths))
		seen := make(map[string]bool, len(input.Paths))
		for _, location := range input.Paths {
			name, err := managedPath(location)
			if err != nil {
				writeFileError(c, err)
				return
			}
			if name == "." {
				writeFileError(c, fs.ErrInvalid)
				return
			}
			if !seen[name] {
				paths = append(paths, "/"+filepath.ToSlash(name))
				seen[name] = true
			}
		}
		payload, _ := json.Marshal(fileDeleteTaskInput{Paths: paths})
		actor := c.MustGet("panelUser").(*auth.User)
		id, err := store.EnqueueTask(c.Request.Context(), actor.ID, fileDeleteTaskKind, fmt.Sprintf("强制删除 %d 项", len(paths)), string(payload))
		if err != nil {
			authError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"id": id})
	}
}

func RegisterFileTaskHandlers(handlers map[string]auth.TaskHandler, store *auth.Store, dataDir string) {
	handlers[fileDeleteTaskKind] = fileDeleteTaskHandler(string(filepath.Separator))
	handlers[fileBatchTaskKind] = fileBatchTaskHandler(string(filepath.Separator))
	handlers[fileArchiveTaskKind] = fileArchiveAuditHandler(store, fileArchiveTaskHandler(string(filepath.Separator), dataDir))
	handlers[fileSearchTaskKind] = fileSearchTaskHandler(string(filepath.Separator), dataDir)
}

func fileDeleteTaskHandler(base string) auth.TaskHandler {
	return func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var input fileDeleteTaskInput
		if err := json.Unmarshal([]byte(task.Input), &input); err != nil {
			return "无法读取删除任务参数", err
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return "无法打开文件管理根目录", err
		}
		defer root.Close()
		var output strings.Builder
		var failures error
		for _, location := range input.Paths {
			if err := ctx.Err(); err != nil {
				return output.String(), err
			}
			name, err := managedPath(location)
			if err == nil && name == "." {
				err = fs.ErrInvalid
			}
			if err == nil {
				err = checkManagedParent(root, name)
			}
			if errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintf(&output, "已不存在 %q\n", location)
			} else if err == nil {
				fmt.Fprintf(&output, "正在删除 %q\n", location)
				auth.ReportTaskOutput(ctx, output.String())
				err = root.RemoveAll(name)
				if err == nil {
					fmt.Fprintf(&output, "已删除 %q\n", location)
				}
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				fmt.Fprintf(&output, "删除失败 %q：%v\n", location, err)
				failures = errors.Join(failures, err)
			}
			auth.ReportTaskOutput(ctx, output.String())
		}
		return output.String(), failures
	}
}

func checkManagedParent(root *os.Root, name string) error {
	info, err := regularOrDirectory(root, filepath.Dir(name))
	if err == nil && !info.IsDir() {
		return errFileType
	}
	return err
}

func relocateManagedFile(root *os.Root, name, destination string, copyFile bool) error {
	target, err := managedPath(destination)
	if err != nil {
		return err
	}
	if target == "." {
		return fs.ErrInvalid
	}
	if err := checkManagedParent(root, target); err != nil {
		return err
	}
	if copyFile {
		file, _, err := openRegularFile(root, name)
		if err != nil {
			return err
		}
		defer file.Close()
		return createManagedFile(root, target, file)
	}
	if _, err := regularOrDirectory(root, name); err != nil {
		return err
	}
	return renameManagedNoReplace(root, name, target)
}

func pasteManagedEntry(ctx context.Context, root *os.Root, source, destination string, copyEntry bool) error {
	parent, err := managedPath(destination)
	if err != nil {
		return err
	}
	if source == "." {
		return fs.ErrInvalid
	}
	info, err := regularOrDirectory(root, parent)
	if err != nil {
		return err
	}
	if !info.IsDir() || parent == source || strings.HasPrefix(parent, source+string(filepath.Separator)) {
		return errFileType
	}
	if _, err := regularOrDirectory(root, source); err != nil {
		return err
	}
	if !copyEntry {
		return publishManagedPaste(ctx, root, source, source, parent)
	}
	stage := filepath.Join(parent, ".easy-deploy-copy-"+rand.Text())
	if err := root.Mkdir(stage, 0o700); err != nil {
		return err
	}
	defer root.RemoveAll(stage)
	payload := filepath.Join(stage, "entry")
	err = fs.WalkDir(root.FS(), filepath.ToSlash(source), func(location string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(source, filepath.FromSlash(location))
		if err != nil {
			return err
		}
		target := filepath.Join(payload, relative)
		switch {
		case entry.IsDir():
			return root.Mkdir(target, 0o755)
		case entry.Type().IsRegular():
			file, original, err := openRegularFile(root, filepath.FromSlash(location))
			if err != nil {
				return err
			}
			defer file.Close()
			if err := createManagedFile(root, target, file); err != nil {
				return err
			}
			return root.Chmod(target, original.Mode().Perm())
		case entry.Type()&fs.ModeSymlink != 0:
			link, err := root.Readlink(filepath.FromSlash(location))
			if err != nil {
				return err
			}
			return root.Symlink(link, target)
		default:
			return errFileType
		}
	})
	if err != nil {
		return err
	}
	return publishManagedPaste(ctx, root, payload, source, parent)
}

func publishManagedPaste(ctx context.Context, root *os.Root, payload, source, parent string) error {
	base := filepath.Base(source)
	original := base
	firstSuffix := 0
	if marker := strings.LastIndex(base, "_copy"); marker >= 0 {
		suffix := base[marker+len("_copy"):]
		number, err := strconv.Atoi(suffix)
		if suffix == "" || (err == nil && number >= 0 && number < int(^uint(0)>>1)-1) {
			base = base[:marker]
			firstSuffix = number + 1
		}
	}
	for index := -1; ; {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := original
		if index >= 0 {
			name = base + "_copy"
			if index > 0 {
				name += strconv.Itoa(index)
			}
		}
		if index < 0 {
			index = firstSuffix
		} else {
			index++
		}
		target := filepath.Join(parent, name)
		if target == source {
			continue
		}
		if err := renameManagedNoReplace(root, payload, target); !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
}

func saveManagedText(root *os.Root, name, text, version string, forceWrite bool) (string, error) {
	file, original, err := openRegularFile(root, name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := readEditableFile(file)
	if err != nil {
		return "", err
	}
	_, encoding, ok := managedText(data)
	if !ok {
		return "", errFileType
	}
	if fileVersion(data) != version {
		return "", errFileConflict
	}
	previous := data
	data = encodeManagedText(text, encoding)
	if len(data) > maxEditableFile {
		return "", errFileSize
	}
	if _, _, ok := managedText(data); !ok {
		return "", errFileType
	}
	if !forceWrite {
		if err := writeManagedTextInPlace(root, name, original, previous, data); err != nil {
			return "", err
		}
		return fileVersion(data), nil
	}
	temporary := filepath.Join(filepath.Dir(name), ".easy-deploy-save-"+rand.Text())
	replacement, err := root.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer root.Remove(temporary)
	err = prepareManagedReplacement(file, replacement, original, data)
	err = errors.Join(err, replacement.Close())
	if err != nil {
		return "", err
	}
	current, err := regularOrDirectory(root, name)
	if err != nil || !os.SameFile(original, current) || current.ModTime() != original.ModTime() || current.Size() != original.Size() {
		return "", errFileConflict
	}
	if err := root.Rename(temporary, name); err != nil {
		return "", err
	}
	return fileVersion(data), nil
}

func writeManagedTextInPlace(root *os.Root, name string, original fs.FileInfo, previous, data []byte) (err error) {
	file, err := openManagedRegular(root, name, os.O_RDWR)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	current, err := file.Stat()
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(original, current) ||
		current.ModTime() != original.ModTime() || current.Size() != original.Size() {
		return errFileConflict
	}
	if current.Mode().Perm()&0o222 == 0 {
		return errFileReadOnly
	}
	pathInfo, err := regularOrDirectory(root, name)
	if err != nil || !os.SameFile(current, pathInfo) {
		return errFileConflict
	}
	written, err := file.WriteAt(data, 0)
	if err == nil {
		err = file.Truncate(int64(len(data)))
	}
	if err != nil && written > 0 {
		if _, restoreErr := file.WriteAt(previous, 0); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return errors.Join(err, file.Truncate(int64(len(previous))))
	}
	return err
}

func writeFileError(c *gin.Context, err error) {
	status, message := http.StatusUnprocessableEntity, "文件操作失败"
	var maxBytes *http.MaxBytesError
	switch {
	case errors.Is(err, syscall.EROFS):
		status, message = http.StatusForbidden, "当前文件系统为只读，无法写入"
	case errors.Is(err, errFileReadOnly):
		status, message = http.StatusForbidden, errFileReadOnly.Error()
	case errors.Is(err, fs.ErrInvalid):
		status, message = http.StatusBadRequest, "路径或请求无效"
	case errors.Is(err, fs.ErrNotExist):
		status, message = http.StatusNotFound, "文件或目录不存在"
	case errors.Is(err, errDirNotEmpty):
		status, message = http.StatusConflict, errDirNotEmpty.Error()
	case errors.Is(err, fs.ErrExist), errors.Is(err, errFileConflict):
		c.Header("X-File-Conflict", "true")
		status, message = http.StatusConflict, "文件已变化或目标已存在，请刷新后重试"
	case errors.Is(err, fs.ErrPermission):
		status, message = http.StatusForbidden, "没有权限访问此路径"
	case errors.Is(err, errFileType):
		status, message = http.StatusUnsupportedMediaType, "此文件类型不支持该操作"
	case errors.Is(err, errLinkLoop):
		status, message = http.StatusUnprocessableEntity, errLinkLoop.Error()
	case errors.Is(err, errFileSize), errors.As(err, &maxBytes):
		status, message = http.StatusRequestEntityTooLarge, "文件超过此操作允许的大小"
	}
	c.JSON(status, gin.H{"error": message})
}
