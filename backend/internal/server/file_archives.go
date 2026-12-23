package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

var (
	numericVolume = regexp.MustCompile(`(?i)\.(\d{3,})$`)
	rarVolume     = regexp.MustCompile(`(?i)\.part(\d+)\.rar$`)
	oldRARVolume  = regexp.MustCompile(`(?i)\.r\d{2}$`)
	oldZIPVolume  = regexp.MustCompile(`(?i)\.z\d{2}$`)
)

func archiveFormat(name string) string {
	name = strings.ToLower(name)
	name = numericVolume.ReplaceAllString(name, "")
	switch {
	case strings.HasSuffix(name, ".tgz"), strings.HasSuffix(name, ".tar.gz"):
		return "tar.gz"
	case strings.HasSuffix(name, ".tbz2"), strings.HasSuffix(name, ".tar.bz2"):
		return "tar.bz2"
	case strings.HasSuffix(name, ".txz"), strings.HasSuffix(name, ".tar.xz"):
		return "tar.xz"
	case oldRARVolume.MatchString(name):
		return "rar"
	case oldZIPVolume.MatchString(name):
		return "zip"
	}
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	switch ext {
	case "tar", "zip", "rar", "7z", "gz", "bz2", "xz":
		return ext
	default:
		return ""
	}
}

func (r *archiveRuntime) compress(ctx context.Context, input fileArchiveInput, archive string) error {
	sources := make([]string, 0, len(input.Paths))
	names := make([]string, 0, len(input.Paths))
	for _, location := range input.Paths {
		name, _ := managedPath(location)
		if _, err := regularOrDirectory(r.root, name); err != nil {
			return err
		}
		if err := r.validateTree(ctx, name, false); err != nil {
			return err
		}
		sources = append(sources, name)
		names = append(names, "./"+filepath.Base(name))
	}
	r.report(ctx, "压缩 %d 项，格式 %s", len(names), input.Format)
	target := "/output/" + archive
	compressFlags := []string{"-spd", "-sse"}
	if input.Format == "tar.gz" {
		tarName := filepath.Join(r.output, "payload.tar")
		tarArgs := append([]string{"a", "-ttar"}, compressFlags...)
		r.report(ctx, "打包为 TAR")
		if err := r.run(ctx, sources, nil, append(append(tarArgs, "--", "/output/payload.tar"), names...)...); err != nil {
			return err
		}
		r.report(ctx, "压缩 GZIP")
		if err := r.run(ctx, nil, nil, "a", "-tgzip", "--", target, "/output/payload.tar"); err != nil {
			return err
		}
		if err := r.root.Remove(tarName); err != nil {
			return err
		}
		if input.VolumeMiB > 0 {
			return r.splitArchive(ctx, filepath.Join(r.output, archive), int64(input.VolumeMiB)<<20)
		}
		return nil
	}
	args := append([]string{"a", "-t" + input.Format}, compressFlags...)
	if r.password != "" {
		args = append(args, "-p")
		if input.Format == "zip" {
			args = append(args, "-mem=AES256")
		}
	}
	if input.VolumeMiB > 0 {
		args = append(args, "-v"+strconv.Itoa(input.VolumeMiB)+"m")
	}
	return r.run(ctx, sources, nil, append(append(args, "--", target), names...)...)
}

func (r *archiveRuntime) extract(ctx context.Context, input fileArchiveInput, stage string) error {
	source, _ := managedPath(input.Paths[0])
	parts, err := r.archiveParts(source)
	if err != nil {
		return err
	}
	format := archiveFormat(filepath.Base(source))
	r.report(ctx, "解压 %q，格式 %s，读取 %d 个文件", input.Paths[0], format, len(parts))
	if format == "tar" || strings.HasPrefix(format, "tar.") {
		payload := parts[0]
		if numericVolume.MatchString(filepath.Base(source)) {
			payload = filepath.Join(stage, "joined."+format)
			if err := r.joinArchive(ctx, parts, payload); err != nil {
				return err
			}
		}
		if format != "tar" {
			r.report(ctx, "解开 %s 压缩层", format)
			unpacked := filepath.Join(stage, "payload.tar")
			file, err := r.root.OpenFile(unpacked, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return err
			}
			codec := map[string]string{"tar.gz": "gzip", "tar.bz2": "bzip2", "tar.xz": "xz"}[format]
			err = r.run(ctx, []string{payload}, file, "x", "-so", "-bso0", "-t"+codec, "--", "/input/"+filepath.Base(payload))
			if err := errors.Join(err, file.Close()); err != nil {
				return err
			}
			payload = unpacked
		}
		r.report(ctx, "展开 TAR")
		return r.run(ctx, []string{payload}, nil, "x", "-ttar", "-y", "-o/output", "--", "/input/"+filepath.Base(payload))
	}
	args := []string{"x", "-y", "-spd", "-o/output"}
	// 解压时空的 -p 会被当成空密码。让 7-Zip 提示并从标准输入读取密码。
	return r.run(ctx, parts, nil, append(args, "--", "/input/"+filepath.Base(parts[0]))...)
}

type archiveCopyReader struct {
	ctx context.Context
	src io.Reader
}

func (reader archiveCopyReader) Read(data []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.src.Read(data)
}

func (r *archiveRuntime) splitArchive(ctx context.Context, source string, limit int64) (err error) {
	file, err := r.root.Open(source)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, file.Close())
		if err == nil {
			err = r.root.Remove(source)
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	remaining := info.Size()
	for index := 1; remaining > 0; index++ {
		part, err := r.root.OpenFile(fmt.Sprintf("%s.%03d", source, index), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		size := min(remaining, limit)
		_, err = io.CopyN(part, archiveCopyReader{ctx, file}, size)
		if err := errors.Join(err, part.Close()); err != nil {
			return err
		}
		remaining -= size
		auth.ReportTaskOutput(ctx, fmt.Sprintf("%s已写入第 %d 卷，剩余 %d 字节\n", r.log.String(), index, remaining))
	}
	return nil
}

func (r *archiveRuntime) joinArchive(ctx context.Context, parts []string, target string) (err error) {
	output, err := r.root.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, output.Close()) }()
	for index, name := range parts {
		part, err := r.root.Open(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(output, archiveCopyReader{ctx, part})
		if err := errors.Join(err, part.Close()); err != nil {
			return err
		}
		auth.ReportTaskOutput(ctx, fmt.Sprintf("%s已合并 %d/%d 卷\n", r.log.String(), index+1, len(parts)))
	}
	return nil
}

func (r *archiveRuntime) archiveParts(source string) ([]string, error) {
	parent := filepath.Dir(source)
	if info, err := regularOrDirectory(r.root, source); err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(errFileType, err)
	}
	name := filepath.Base(source)
	var matcher *regexp.Regexp
	var lead string
	switch {
	case numericVolume.MatchString(name):
		stem := numericVolume.ReplaceAllString(name, "")
		matcher = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(stem) + `\.(\d{3,})$`)
	case rarVolume.MatchString(name):
		stem := rarVolume.ReplaceAllString(name, "")
		matcher = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(stem) + `\.part(\d+)\.rar$`)
	case archiveFormat(name) == "rar":
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		lead = stem + ".rar"
		matcher = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(stem) + `\.r(\d{2})$`)
	case archiveFormat(name) == "zip":
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		lead = stem + ".zip"
		matcher = regexp.MustCompile(`(?i)^` + regexp.QuoteMeta(stem) + `\.z(\d{2})$`)
	}
	if matcher == nil {
		return []string{source}, nil
	}

	type volume struct {
		name  string
		index int
	}
	entries, err := fs.ReadDir(r.root.FS(), filepath.ToSlash(parent))
	if err != nil {
		return nil, err
	}
	var volumes []volume
	var first string
	for _, entry := range entries {
		if lead != "" && strings.EqualFold(entry.Name(), lead) {
			if !entry.Type().IsRegular() || first != "" {
				return nil, errFileType
			}
			first = filepath.Join(parent, entry.Name())
			continue
		}
		if matches := matcher.FindStringSubmatch(entry.Name()); matches != nil {
			index, err := strconv.Atoi(matches[1])
			if err != nil || !entry.Type().IsRegular() {
				return nil, errFileType
			}
			volumes = append(volumes, volume{filepath.Join(parent, entry.Name()), index})
		}
	}
	if lead != "" && first == "" || lead == "" && len(volumes) == 0 {
		return nil, errors.New("未找到压缩包的首卷")
	}
	slices.SortFunc(volumes, func(a, b volume) int { return a.index - b.index })
	parts := make([]string, 0, len(volumes)+1)
	if first != "" {
		parts = append(parts, first)
	}
	start := 1
	if lead != "" && archiveFormat(name) == "rar" {
		start = 0
	}
	for offset, part := range volumes {
		if part.index != start+offset {
			return nil, fmt.Errorf("分卷不连续，缺少或重复第 %d 卷", start+offset)
		}
		parts = append(parts, part.name)
	}
	return parts, nil
}
