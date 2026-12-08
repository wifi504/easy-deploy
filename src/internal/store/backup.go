package store

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ExportBackup includes the encryption key because the SQLite snapshot alone
// cannot restore credentials. Callers must make this explicit to administrators.
func (s *Store) ExportBackup(path string) error {
	staging, err := os.MkdirTemp(filepath.Dir(path), ".backup-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	database := filepath.Join(staging, "easy-deploy.db")
	if err := s.Backup(database); err != nil {
		return err
	}
	output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		output.Close()
		if !complete {
			os.Remove(path)
		}
	}()
	archive := zip.NewWriter(output)
	for _, name := range []string{"easy-deploy.db", "secrets.key"} {
		source := filepath.Join(s.Dir, name)
		if name == "easy-deploy.db" {
			source = database
		}
		if err := addBackupFile(archive, name, source); err != nil {
			archive.Close()
			return err
		}
	}
	readme, err := archive.Create("RESTORE.txt")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(readme, "此备份包含凭据解密密钥，请妥善保管。恢复前停止 easy-deploy 管理服务并备份整个原数据目录；将 easy-deploy.db 与 secrets.key 成对恢复至 ~/.easy-deploy/，不要混用旧 WAL/SHM 文件。备份不含业务容器、卷、静态文件。恢复后先核对线上现场，再启用自动部署；复制到新机器后先重新生成实例身份。")
	if err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := output.Sync(); err != nil {
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	complete = true
	return nil
}

func addBackupFile(archive *zip.Writer, name, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	header := &zip.FileHeader{Name: name, Method: zip.Deflate}
	header.SetMode(0600)
	entry, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, file)
	return err
}
