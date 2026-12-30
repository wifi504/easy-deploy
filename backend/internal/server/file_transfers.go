package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const maxTransferChunk = 8 << 20
const transferStageReadme = `Easy Deploy 上传暂存目录

此目录用于存放上传中的文件数据，以便断点续传。它与上传目标位于同一挂载点，校验成功后，暂存文件会移动到目标位置。

只要还有正在上传、暂停或中断后需要继续的任务，请保留此目录。若不再需要续传，请先在面板取消相关上传任务。全部任务完成或取消后，面板会清理空的暂存目录。

如果只剩这份 README 或空的 transfers 目录，且没有未完成的上传，可以删除此暂存目录。Easy Deploy 的主数据目录另有用途，请勿删除。
`

type fileTransfer struct {
	Kind              string `json:"kind"`
	Path              string `json:"path"`
	Name              string `json:"name,omitempty"`
	Size              int64  `json:"size"`
	Offset            int64  `json:"offset"`
	Rate              int64  `json:"rate"`
	Stage             string `json:"stage,omitempty"`
	BatchID           string `json:"batchId,omitempty"`
	Version           string `json:"version,omitempty"`
	Digest            string `json:"digest,omitempty"`
	Done              bool   `json:"done"`
	OverwriteRevision string `json:"overwriteRevision,omitempty"`
}

type fileTransfers struct {
	store    *auth.Store
	manager  *fileManager
	active   sync.Map
	pacingMu sync.Mutex
	pacing   map[string]*uploadPace
}

type uploadPace struct {
	token    chan struct{}
	users    int
	schedule transferSchedule
}

func (t *fileTransfers) uploadPacer(key string) (*uploadPace, func()) {
	t.pacingMu.Lock()
	defer t.pacingMu.Unlock()
	if t.pacing == nil {
		t.pacing = make(map[string]*uploadPace)
	}
	pacer := t.pacing[key]
	if pacer == nil {
		pacer = &uploadPace{token: make(chan struct{}, 1)}
		t.pacing[key] = pacer
	}
	pacer.users++
	return pacer, func() {
		t.pacingMu.Lock()
		defer t.pacingMu.Unlock()
		pacer.users--
		if pacer.users == 0 {
			delete(t.pacing, key)
		}
	}
}

func (m *fileManager) registerFileTransfers(group *gin.RouterGroup, store *auth.Store) {
	transfers := &fileTransfers{store: store, manager: m}
	group.POST("/transfers", transfers.create)
	group.POST("/upload-plan", m.planUpload)
	group.GET("/transfers/:id", transfers.withTransfer(transfers.status))
	group.PATCH("/transfers/:id", transfers.withTransfer(transfers.chunk))
	group.POST("/transfers/:id/finish", transfers.withTransfer(transfers.finish))
	group.DELETE("/transfers/:id", transfers.withTransfer(transfers.cancel))
	group.GET("/transfers/:id/download", transfers.withTransfer(transfers.download))
	group.HEAD("/transfers/:id/download", transfers.withTransfer(transfers.download))
}

func transferUser(c *gin.Context) int64 { return c.MustGet("panelUser").(*auth.User).ID }
func (t *fileTransfers) save(c *gin.Context, id string, transfer *fileTransfer) error {
	raw, err := json.Marshal(transfer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
	defer cancel()
	return t.store.SaveFileTransfer(ctx, transferUser(c), id, raw)
}

func (t *fileTransfers) withTransfer(handler func(*gin.Context, *os.Root, string, *fileTransfer) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if _, busy := t.active.LoadOrStore(id, struct{}{}); busy {
			c.JSON(http.StatusConflict, gin.H{"error": "传输正在处理，请稍后重试"})
			return
		}
		defer t.active.Delete(id)
		raw, err := t.store.FileTransfer(c.Request.Context(), transferUser(c), id)
		if errors.Is(err, sql.ErrNoRows) {
			err = fs.ErrNotExist
		}
		if err != nil {
			writeFileError(c, err)
			return
		}
		var transfer fileTransfer
		if err = json.Unmarshal(raw, &transfer); err != nil {
			authError(c, err)
			return
		}
		root, err := os.OpenRoot(t.manager.base)
		if err != nil {
			writeFileError(c, err)
			return
		}
		defer root.Close()
		if err = handler(c, root, id, &transfer); err != nil && !c.Writer.Written() {
			writeFileError(c, err)
		}
	}
}

func (t *fileTransfers) create(c *gin.Context) {
	var in struct {
		Kind              string `json:"kind"`
		Path              string `json:"path"`
		Name              string `json:"name"`
		Size              int64  `json:"size"`
		Rate              int64  `json:"rate"`
		RequestID         string `json:"requestId"`
		BatchID           string `json:"batchId"`
		OverwriteRevision string `json:"overwriteRevision"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if c.ShouldBindJSON(&in) != nil || in.Size < 0 || in.Rate < 0 || in.Rate > 1<<40 {
		writeFileError(c, fs.ErrInvalid)
		return
	}
	name, err := managedPath(in.Path)
	if err != nil || name == "." {
		writeFileError(c, errors.Join(fs.ErrInvalid, err))
		return
	}
	root, err := os.OpenRoot(t.manager.base)
	if err != nil {
		writeFileError(c, err)
		return
	}
	defer root.Close()
	id := rand.Text()
	transfer := fileTransfer{Kind: in.Kind, Path: name, Rate: in.Rate, Size: in.Size}
	switch in.Kind {
	case "upload":
		key, parseErr := hex.DecodeString(in.RequestID)
		if parseErr != nil || len(key) != 16 {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		if in.BatchID != "" {
			batch, err := hex.DecodeString(in.BatchID)
			if err != nil || len(batch) != 16 {
				writeFileError(c, fs.ErrInvalid)
				return
			}
			transfer.BatchID = hex.EncodeToString(batch)
		}
		id = fmt.Sprintf("%d-%x", transferUser(c), key)
		if _, busy := t.active.LoadOrStore(id, struct{}{}); busy {
			c.JSON(http.StatusConflict, gin.H{"error": "传输正在初始化，请稍后重试"})
			return
		}
		defer t.active.Delete(id)
		if raw, readErr := t.store.FileTransfer(c.Request.Context(), transferUser(c), id); readErr == nil {
			var existing fileTransfer
			if json.Unmarshal(raw, &existing) != nil || existing.Kind != in.Kind || existing.Path != name || existing.Size != in.Size || existing.Rate != in.Rate || existing.BatchID != transfer.BatchID || existing.OverwriteRevision != in.OverwriteRevision {
				writeFileError(c, errFileConflict)
				return
			}
			c.JSON(http.StatusOK, gin.H{"id": id, "offset": existing.Offset, "size": existing.Size})
			return
		} else if !errors.Is(readErr, sql.ErrNoRows) {
			authError(c, readErr)
			return
		}
		if err = checkManagedParent(root, name); err == nil {
			current, statErr := managedConflictFiles(root).Stat(in.Path)
			switch {
			case in.OverwriteRevision == "" && errors.Is(statErr, fs.ErrNotExist):
			case in.OverwriteRevision != "" && statErr == nil && current.Mode.IsRegular() && current.Revision == in.OverwriteRevision:
				transfer.OverwriteRevision = in.OverwriteRevision
			case statErr != nil && !errors.Is(statErr, fs.ErrNotExist):
				err = statErr
			default:
				err = fs.ErrExist
			}
		}
		if err == nil {
			transfer.Stage, err = t.stage(root, filepath.Dir(name), id)
		}
	case "download":
		if in.Name == "" || len(in.Name) > 255 || in.Name == "." || in.Name == ".." || strings.ContainsAny(in.Name, "/\\\x00\r\n") {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		var file *os.File
		var info fs.FileInfo
		file, info, err = openRegularFile(root, name)
		if err == nil {
			defer file.Close()
			transfer.Name = in.Name
			transfer.Size = info.Size()
			transfer.Version = transferFileVersion(info)
		}
	default:
		err = fs.ErrInvalid
	}
	if err != nil {
		writeFileError(c, err)
		return
	}
	if err = t.save(c, id, &transfer); err != nil {
		if transfer.Stage != "" {
			_ = t.removeStage(root, transfer.Stage, true)
		}
		authError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id, "offset": 0, "size": transfer.Size})
}

func (t *fileTransfers) stage(root *os.Root, parent, id string) (string, error) {
	return createFileWorkspace(root, t.store.DataDir(), parent, "transfers", id, nil)
}

func (t *fileTransfers) removeStage(root *os.Root, stage string, discard bool) error {
	return removeFileWorkspace(root, t.store.DataDir(), stage, discard)
}

func (t *fileTransfers) status(c *gin.Context, root *os.Root, _ string, f *fileTransfer) error {
	state := gin.H{"offset": f.Offset, "size": f.Size, "done": f.Done}
	if c.Request.Method == http.MethodGet && c.Query("verifyPrefix") == "1" && f.Kind == "upload" && !f.Done && f.Offset > 0 {
		if f.Digest != "" && f.Offset == f.Size {
			state["prefixDigest"] = f.Digest
			c.JSON(http.StatusOK, state)
			return nil
		}
		payload := filepath.Join(f.Stage, "payload")
		if err := checkManagedParent(root, payload); err != nil {
			return err
		}
		file, _, err := openRegularFile(root, payload)
		if err != nil {
			return err
		}
		defer file.Close()
		h := sha256.New()
		if _, err := io.CopyN(h, archiveCopyReader{ctx: c.Request.Context(), src: file}, f.Offset); err != nil {
			return err
		}
		state["prefixDigest"] = hex.EncodeToString(h.Sum(nil))
	}
	c.JSON(http.StatusOK, state)
	return nil
}

func (t *fileTransfers) chunk(c *gin.Context, root *os.Root, id string, f *fileTransfer) error {
	offset, err := strconv.ParseInt(c.GetHeader("Upload-Offset"), 10, 64)
	length, lengthErr := strconv.ParseInt(c.GetHeader("Upload-Length"), 10, 64)
	checksum, hashErr := hex.DecodeString(c.GetHeader("Upload-SHA256"))
	if err != nil || lengthErr != nil || hashErr != nil || len(checksum) != sha256.Size ||
		f.Kind != "upload" || f.Done || length <= 0 || length > maxTransferChunk || offset < 0 || offset > f.Size-length {
		return fs.ErrInvalid
	}
	if offset != f.Offset {
		c.JSON(http.StatusConflict, gin.H{"offset": f.Offset, "error": "上传偏移已更新"})
		return nil
	}
	if f.Digest != "" {
		return errFileConflict
	}
	if err := checkManagedParent(root, filepath.Join(f.Stage, "payload")); err != nil {
		return err
	}
	file, err := root.OpenFile(filepath.Join(f.Stage, "payload"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() < offset {
		return errFileConflict
	}
	if err = file.Truncate(offset); err != nil {
		return err
	}
	if _, err = file.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	body := http.MaxBytesReader(c.Writer, c.Request.Body, length)
	reader := &transferReader{ctx: c.Request.Context(), reader: body, rate: f.Rate}
	if f.Rate > 0 && f.BatchID != "" {
		pacer, release := t.uploadPacer(fmt.Sprintf("%d-%s", transferUser(c), f.BatchID))
		defer release()
		reader.pacer = pacer
	}
	n, err := io.Copy(io.MultiWriter(file, h), reader)
	if err != nil {
		return err
	}
	if n != length || hex.EncodeToString(h.Sum(nil)) != hex.EncodeToString(checksum) {
		return fs.ErrInvalid
	}
	if err = file.Sync(); err != nil {
		return err
	}
	f.Offset += n
	if err = t.save(c, id, f); err != nil {
		return err
	}
	return t.status(c, root, id, f)
}

func transferDigest(ctx context.Context, root *os.Root, name string) (string, error) {
	file, _, err := openRegularFile(root, name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	h := sha256.New()
	if _, err := io.Copy(h, archiveCopyReader{ctx: ctx, src: file}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (t *fileTransfers) finish(c *gin.Context, root *os.Root, id string, f *fileTransfer) error {
	if f.Kind != "upload" || f.Offset != f.Size {
		return fs.ErrInvalid
	}
	if f.Done {
		_ = t.removeStage(root, f.Stage, false)
		return t.status(c, root, id, f)
	}
	audit, ok := beginHostAudit(c, t.store, auth.AuditFiles, "/"+filepath.ToSlash(f.Path), "file-upload", "上传宿主机文件")
	if !ok {
		return nil
	}
	defer audit()
	payload := filepath.Join(f.Stage, "payload")
	if err := checkManagedParent(root, payload); err != nil {
		return err
	}
	if err := checkManagedParent(root, f.Path); err != nil {
		return err
	}
	if f.Size == 0 && f.Digest == "" {
		file, err := root.OpenFile(payload, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			err = file.Close()
		}
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	ctx := c.Request.Context()
	if f.Digest == "" {
		info, err := regularOrDirectory(root, payload)
		if err != nil {
			return err
		}
		if info.Size() != f.Size {
			return errFileConflict
		}
		f.Digest, err = transferDigest(ctx, root, payload)
		if err != nil {
			return err
		}
		if err = t.save(c, id, f); err != nil {
			return err
		}
	}
	if err := publishUploadPayload(root, payload, f); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		digest, digestErr := transferDigest(ctx, root, f.Path)
		if digestErr != nil || digest != f.Digest {
			return errFileConflict
		}
	}
	f.Done = true
	if err := t.save(c, id, f); err != nil {
		return err
	}
	_ = t.removeStage(root, f.Stage, false)
	return t.status(c, root, id, f)
}
func publishUploadPayload(root *os.Root, payload string, transfer *fileTransfer) error {
	if transfer.OverwriteRevision == "" {
		return renameManagedNoReplace(root, payload, transfer.Path)
	}
	if _, err := root.Lstat(payload); err != nil {
		return err
	}
	location := "/" + filepath.ToSlash(transfer.Path)
	current, err := managedConflictFiles(root).Stat(location)
	if err != nil || !current.Mode.IsRegular() || current.Revision != transfer.OverwriteRevision {
		return errFileConflict
	}
	info, err := root.Lstat(transfer.Path)
	if err != nil {
		return err
	}
	if err := root.Chmod(payload, info.Mode().Perm()); err != nil {
		return err
	}
	return root.Rename(payload, transfer.Path)
}

func (t *fileTransfers) cancel(c *gin.Context, root *os.Root, id string, f *fileTransfer) error {
	if f.Stage != "" {
		if err := t.removeStage(root, f.Stage, true); err != nil {
			return err
		}
	}
	if err := t.store.RemoveFileTransfer(c.Request.Context(), transferUser(c), id); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

type transferReader struct {
	ctx      context.Context
	reader   io.Reader
	rate     int64
	pacer    *uploadPace
	schedule transferSchedule
}

func (r *transferReader) Read(data []byte) (int, error) {
	if r.rate <= 0 {
		return r.reader.Read(data)
	}
	block := max(1, min(32<<10, r.rate/10))
	n, err := r.reader.Read(data[:min(int(block), len(data))])
	if n == 0 {
		return n, err
	}
	schedule := &r.schedule
	if r.pacer != nil {
		select {
		case r.pacer.token <- struct{}{}:
			defer func() { <-r.pacer.token }()
			schedule = &r.pacer.schedule
		case <-r.ctx.Done():
			return n, r.ctx.Err()
		}
	}
	if waitErr := waitTransferDelay(r.ctx, schedule.delay(time.Now(), n, r.rate)); waitErr != nil {
		return n, waitErr
	}
	return n, err
}

func waitTransferDelay(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type transferWriter struct {
	http.ResponseWriter
	ctx      context.Context
	rate     int64
	schedule transferSchedule
}

type transferSchedule struct {
	deadline time.Time
}

func (s *transferSchedule) delay(now time.Time, n int, rate int64) time.Duration {
	interval := time.Duration(n) * time.Second / time.Duration(rate)
	// 将短暂的定时器超时和读写耗时计入节拍，长时间阻塞后不补发积压流量。
	if s.deadline.IsZero() || now.Sub(s.deadline) > interval {
		s.deadline = now
	}
	s.deadline = s.deadline.Add(interval)
	return s.deadline.Sub(now)
}

func (w *transferWriter) Write(data []byte) (int, error) {
	if w.rate <= 0 {
		return w.ResponseWriter.Write(data)
	}
	total := 0
	for len(data) > 0 {
		n := min(len(data), int(max(1, min(32<<10, w.rate/10))))
		if err := waitTransferDelay(w.ctx, w.schedule.delay(time.Now(), n, w.rate)); err != nil {
			return total, err
		}
		written, err := w.ResponseWriter.Write(data[:n])
		total += written
		if err != nil {
			return total, err
		}
		if written != n {
			return total, io.ErrShortWrite
		}
		data = data[n:]
	}
	return total, nil
}
func (t *fileTransfers) download(c *gin.Context, root *os.Root, _ string, f *fileTransfer) error {
	if f.Kind != "download" {
		return fs.ErrInvalid
	}
	file, info, err := openRegularFile(root, f.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	if transferFileVersion(info) != f.Version {
		return errFileConflict
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	c.Header("ETag", fmt.Sprintf("%q", f.Version))
	c.Header("Cache-Control", "private, no-cache, no-transform")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Accel-Buffering", "no")
	http.ServeContent(&transferWriter{ResponseWriter: c.Writer, ctx: c.Request.Context(), rate: f.Rate}, c.Request, f.Name, info.ModTime(), file)
	return nil
}
