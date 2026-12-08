package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	_ "modernc.org/sqlite"
)

var ErrConflict = errors.New("配置已被其他页面修改，请刷新后重试")
var ErrNotFound = errors.New("记录不存在或已删除")

type Store struct {
	DB     *sql.DB
	Dir    string
	cipher cipher.AEAD
	mu     sync.Mutex
}

func ID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	keyPath := filepath.Join(dir, "secrets.key")
	key, err := os.ReadFile(keyPath)
	if os.IsNotExist(err) {
		if _, dbErr := os.Stat(filepath.Join(dir, "easy-deploy.db")); dbErr == nil {
			return nil, errors.New("数据库已存在但 secrets.key 缺失，请恢复原密钥，不能生成新密钥覆盖")
		}
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		_, err = f.Write(key)
		f.Close()
	}
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "easy-deploy.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{DB: db, Dir: dir, cipher: aead}
	var schema int
	if err = db.QueryRow("PRAGMA user_version").Scan(&schema); err != nil {
		db.Close()
		return nil, err
	}
	if schema > 2 {
		db.Close()
		return nil, errors.New("数据库版本高于本程序支持范围")
	}
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;
CREATE TABLE IF NOT EXISTS objects(kind TEXT NOT NULL,id TEXT NOT NULL,parent TEXT NOT NULL DEFAULT '',revision INTEGER NOT NULL,body BLOB NOT NULL,PRIMARY KEY(kind,id));
CREATE INDEX IF NOT EXISTS objects_parent ON objects(kind,parent);
CREATE TABLE IF NOT EXISTS attempts(service TEXT NOT NULL,source TEXT NOT NULL,version TEXT NOT NULL,run TEXT NOT NULL,attempted INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(service,source,version));
CREATE TABLE IF NOT EXISTS events(id INTEGER PRIMARY KEY AUTOINCREMENT,type TEXT NOT NULL,entity TEXT NOT NULL,at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS logs(id INTEGER PRIMARY KEY AUTOINCREMENT,scope TEXT NOT NULL,owner TEXT NOT NULL,run TEXT NOT NULL,level TEXT NOT NULL,phase TEXT NOT NULL,message TEXT NOT NULL,at TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS logs_owner ON logs(owner,id);
CREATE TABLE IF NOT EXISTS sessions(hash TEXT PRIMARY KEY,csrf TEXT NOT NULL,expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS cleanup(path TEXT PRIMARY KEY);
DROP TABLE IF EXISTS outbox;
DROP TABLE IF EXISTS threads;
DELETE FROM objects WHERE kind='notification';
DELETE FROM logs WHERE scope='notification';
PRAGMA user_version=2;`)
	if err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(filepath.Join(dir, "easy-deploy.db"), 0600)
	return s, nil
}
func (s *Store) Seal(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	n := make([]byte, s.cipher.NonceSize())
	if _, err = rand.Read(n); err != nil {
		return nil, err
	}
	return s.cipher.Seal(n, n, b, nil), nil
}
func (s *Store) Unseal(b []byte, v any) error {
	n := s.cipher.NonceSize()
	if len(b) < n {
		return errors.New("加密记录损坏")
	}
	p, err := s.cipher.Open(nil, b[:n], b[n:], nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(p, v)
}
func (s *Store) Get(kind, id string, v any) error {
	var b []byte
	err := s.DB.QueryRow("SELECT body FROM objects WHERE kind=? AND id=?", kind, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.Unseal(b, v)
}
func List[T any](s *Store, kind string) ([]T, error) {
	rows, err := s.DB.Query("SELECT body FROM objects WHERE kind=? ORDER BY rowid", kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var b []byte
		if err = rows.Scan(&b); err != nil {
			return nil, err
		}
		var v T
		if err = s.Unseal(b, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) Put(kind, id, parent string, revision int, v any) error {
	b, err := s.Seal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if revision > 0 {
		res, e := tx.Exec("UPDATE objects SET body=?,parent=?,revision=revision+1 WHERE kind=? AND id=? AND revision=?", b, parent, kind, id, revision)
		if e != nil {
			return e
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			return ErrConflict
		}
	} else {
		if _, err = tx.Exec("INSERT INTO objects(kind,id,parent,revision,body) VALUES(?,?,?,1,?)", kind, id, parent, b); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("INSERT INTO events(type,entity,at) VALUES(?,?,?)", kind, id, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Upsert(kind, id, parent string, v any) error {
	b, err := s.Seal(v)
	if err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec("INSERT INTO objects(kind,id,parent,revision,body) VALUES(?,?,?,1,?) ON CONFLICT(kind,id) DO UPDATE SET body=excluded.body,parent=excluded.parent", kind, id, parent, b)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO events(type,entity,at) VALUES(?,?,?)", kind, id, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Log(scope, owner, run, level, phase, msg string) {
	if len(msg) > 32768 {
		msg = msg[len(msg)-32768:] + "\n[已截断]"
	}
	_, _ = s.DB.Exec("INSERT INTO logs(scope,owner,run,level,phase,message,at) VALUES(?,?,?,?,?,?,?)", scope, owner, run, level, phase, msg, time.Now().UTC().Format(time.RFC3339Nano))
	_, _ = s.DB.Exec("INSERT INTO events(type,entity,at) VALUES('log',?,?)", owner, time.Now().UTC().Format(time.RFC3339Nano))
}
func (s *Store) Logs(owner, run string, before int64) ([]model.Log, error) {
	return s.FilteredLogs(owner, run, before, "", "")
}

func (s *Store) FilteredLogs(owner, run string, before int64, level, phase string) ([]model.Log, error) {
	if before == 0 {
		before = 1 << 62
	}
	q := "SELECT id,scope,owner,run,level,phase,message,at FROM logs WHERE id<?"
	args := []any{before}
	if owner != "" {
		q += " AND owner=?"
		args = append(args, owner)
	}
	if run != "" {
		q += " AND run=?"
		args = append(args, run)
	}
	if level != "" {
		q += " AND level=?"
		args = append(args, level)
	}
	if phase != "" {
		q += " AND phase=?"
		args = append(args, phase)
	}
	q += " ORDER BY id DESC LIMIT 200"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Log{}
	for rows.Next() {
		var l model.Log
		var at string
		if err = rows.Scan(&l.ID, &l.Scope, &l.Owner, &l.RunID, &l.Level, &l.Phase, &l.Message, &at); err != nil {
			return nil, err
		}
		l.At, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, l)
	}
	return out, rows.Err()
}
func (s *Store) Events(after int64) ([]model.Event, error) {
	rows, err := s.DB.Query("SELECT id,type,entity,at FROM events WHERE id>? ORDER BY id LIMIT 500", after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Event{}
	for rows.Next() {
		var e model.Event
		var at string
		if err = rows.Scan(&e.ID, &e.Type, &e.EntityID, &at); err != nil {
			return nil, err
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s *Store) Cursor() int64 {
	var n int64
	_ = s.DB.QueryRow("SELECT coalesce(max(id),0) FROM events").Scan(&n)
	return n
}
func Source(v model.Service) string {
	return strings.Join([]string{v.ConnectionID, v.Owner, v.PackageType, v.Package}, "/")
}
func (s *Store) Reserve(v model.Service, version, run string) (bool, error) {
	r, err := s.DB.Exec("INSERT OR IGNORE INTO attempts(service,source,version,run) VALUES(?,?,?,?)", v.ID, Source(v), version, run)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n == 1, nil
}
func (s *Store) Attempt(run string) error {
	_, err := s.DB.Exec("UPDATE attempts SET attempted=1 WHERE run=?", run)
	return err
}

func (s *Store) Seen(v model.Service, version string) bool {
	var count int
	err := s.DB.QueryRow("SELECT count(*) FROM attempts WHERE service=? AND source=? AND version=?", v.ID, Source(v), version).Scan(&count)
	return err == nil && count > 0
}
func (s *Store) ReleaseReservation(run string) {
	_, _ = s.DB.Exec("DELETE FROM attempts WHERE run=? AND attempted=0", run)
}
func (s *Store) DeleteService(id string) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range []string{"DELETE FROM objects WHERE kind='service' AND id=?", "DELETE FROM objects WHERE kind='run' AND parent=?", "DELETE FROM attempts WHERE service=?", "DELETE FROM logs WHERE owner=?"} {
		if _, err = tx.Exec(stmt, id); err != nil {
			return err
		}
	}
	path := filepath.Join("logs", "services", id)
	if _, err = tx.Exec("INSERT OR IGNORE INTO cleanup(path) VALUES(?)", path); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO events(type,entity,at) VALUES('deleted',?,?)", id, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Cleanup() {
	rows, err := s.DB.Query("SELECT path FROM cleanup")
	if err != nil {
		return
	}
	paths := []string{}
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		paths = append(paths, p)
	}
	rows.Close()
	for _, p := range paths {
		if filepath.IsAbs(p) || strings.Contains(p, "..") {
			continue
		}
		if err = os.RemoveAll(filepath.Join(s.Dir, p)); err == nil {
			_, _ = s.DB.Exec("DELETE FROM cleanup WHERE path=?", p)
		} else {
			s.Log("system", "system", "", "error", "cleanup", "专属文件尚未清理，将稍后重试："+p+"；"+err.Error())
		}
	}
}
func (s *Store) Backup(path string) error {
	if !filepath.IsAbs(path) {
		return fmt.Errorf("备份路径必须绝对")
	}
	_, err := s.DB.Exec("VACUUM INTO '" + strings.ReplaceAll(path, "'", "''") + "'")
	return err
}
