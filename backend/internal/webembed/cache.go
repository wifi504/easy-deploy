package webembed

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const versionFile = ".version"

func Prepare(dataDir string) (http.Handler, func(), error) {
	root, err := prepare(dataDir, embedded)
	if err != nil {
		return nil, nil, err
	}
	if root == nil {
		return nil, func() {}, nil
	}
	handler, err := Handler(root.FS())
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	return handler, func() { _ = root.Close() }, nil
}

func prepare(dataDir string, resources fs.FS) (*os.Root, error) {
	const archiveName = "bundle/web.tar.gz"
	if _, err := fs.Stat(resources, archiveName); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	version, err := fs.ReadFile(resources, "bundle/web.version")
	if err != nil {
		return nil, err
	}
	version = bytes.TrimSpace(version)
	if len(version) != 64 {
		return nil, errors.New("前端资源版本标记无效")
	}
	if _, err := hex.DecodeString(string(version)); err != nil {
		return nil, fmt.Errorf("前端资源版本标记无效：%w", err)
	}

	unlock, err := lockCache(filepath.Join(dataDir, ".web.lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()

	web := filepath.Join(dataDir, "web")
	cached, err := os.ReadFile(filepath.Join(web, versionFile))
	if err == nil && bytes.Equal(cached, version) {
		return os.OpenRoot(web)
	}

	stage, err := os.MkdirTemp(dataDir, ".web-")
	if err != nil {
		return nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stage)
		}
	}()
	next := filepath.Join(stage, "next")
	if err := os.Mkdir(next, 0700); err != nil {
		return nil, err
	}

	archive, err := resources.Open(archiveName)
	if err != nil {
		return nil, err
	}
	defer archive.Close()
	if err := extract(archive, next); err != nil {
		return nil, err
	}
	if info, err := os.Stat(filepath.Join(next, "index.html")); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("前端资源包缺少 index.html")
	}
	if err := os.WriteFile(filepath.Join(next, versionFile), version, 0600); err != nil {
		return nil, err
	}

	previous := filepath.Join(stage, "previous")
	if err := os.Rename(web, previous); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.Rename(next, web); err != nil {
		if restoreErr := os.Rename(previous, web); restoreErr != nil && !errors.Is(restoreErr, fs.ErrNotExist) {
			cleanup = false
			return nil, errors.Join(err, restoreErr)
		}
		return nil, err
	}
	return os.OpenRoot(web)
}

func extract(archive io.Reader, destination string) error {
	compressed, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	defer compressed.Close()

	files := tar.NewReader(compressed)
	for {
		header, err := files.Next()
		if err == io.EOF {
			// 读取到 gzip 流的结尾，检查压缩包是否完整。
			_, err := io.Copy(io.Discard, compressed)
			return err
		}
		if err != nil {
			return err
		}
		name := path.Clean(header.Name)
		if name == "." && header.Typeflag == tar.TypeDir {
			continue
		}
		if !fs.ValidPath(name) || name == "." || name == versionFile || strings.Contains(name, "\\") {
			return fmt.Errorf("无效的前端归档路径：%q", header.Name)
		}
		target := filepath.Join(destination, filepath.FromSlash(name))
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
				return err
			}
			file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(file, files)
			if err := errors.Join(copyErr, file.Close()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("不支持的前端归档条目：%q", header.Name)
		}
	}
}
