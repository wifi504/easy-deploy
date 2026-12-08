package deploy

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func Extract(source, dest string) error {
	count := 0
	var total int64
	write := func(name string, mode os.FileMode, size int64, r io.Reader) error {
		count++
		total += size
		if count > 20000 || size < 0 || total > 1<<30 {
			return errors.New("解压超过文件数或 1 GiB 大小限制")
		}
		if strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, ":") || filepath.IsAbs(name) {
			return fmt.Errorf("不安全归档路径: %s", name)
		}
		clean := filepath.Clean(name)
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return errors.New("归档包含路径穿越")
		}
		target := filepath.Join(dest, clean)
		if mode&os.ModeSymlink != 0 || (!mode.IsRegular() && !mode.IsDir()) {
			return errors.New("不支持归档链接或特殊文件")
		}
		if mode.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		n, err := io.Copy(f, io.LimitReader(r, size+1))
		e := f.Close()
		if err != nil {
			return err
		}
		if n != size {
			return errors.New("归档文件长度错误")
		}
		return e
	}
	if strings.HasSuffix(strings.ToLower(source), ".zip") {
		z, err := zip.OpenReader(source)
		if err != nil {
			return err
		}
		defer z.Close()
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				return err
			}
			err = write(f.Name, f.Mode(), int64(f.UncompressedSize64), r)
			r.Close()
			if err != nil {
				return err
			}
		}
	} else if strings.HasSuffix(source, ".tar.gz") || strings.HasSuffix(source, ".tgz") {
		f, err := os.Open(source)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
				return errors.New("不支持 tar 链接或特殊文件")
			}
			if err = write(h.Name, h.FileInfo().Mode(), h.Size, tr); err != nil {
				return err
			}
		}
	} else {
		return errors.New("只支持 ZIP、tar.gz、tgz")
	}
	if count == 0 {
		return errors.New("归档为空")
	}
	return nil
}
