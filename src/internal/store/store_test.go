package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestEncryptedRecordsAndOptimisticRevision(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	c := model.Connection{ID: "connection", Token: "private-test-token", Revision: 1}
	if err = s.Put("connection", c.ID, "", 0, c); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = s.DB.QueryRow("SELECT body FROM objects WHERE id=?", c.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), c.Token) {
		t.Fatal("plaintext secret in SQLite")
	}
	c.Revision = 2
	if err = s.Put("connection", c.ID, "", 1, c); err != nil {
		t.Fatal(err)
	}
	if err = s.Put("connection", c.ID, "", 1, c); err != ErrConflict {
		t.Fatalf("stale revision accepted: %v", err)
	}
}

func TestAutomaticAttemptSurvivesFailureAndRestart(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := model.Service{ID: "api", ConnectionID: "gitea", Owner: "team", PackageType: "container", Package: "api"}
	if ok, err := s.Reserve(v, "v1", "run-1"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err = s.Attempt("run-1"); err != nil {
		t.Fatal(err)
	}
	s.ReleaseReservation("run-1")
	s.DB.Close()
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	v.Revision = 99
	if ok, err := s.Reserve(v, "v1", "run-2"); err != nil || ok {
		t.Fatalf("attempt forgotten after revision/restart: %v %v", ok, err)
	}
	if ok, err := s.Reserve(v, "v2", "run-3"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	s.ReleaseReservation("run-3")
	if ok, err := s.Reserve(v, "v2", "run-4"); err != nil || !ok {
		t.Fatal("network reservation cannot be retried", ok, err)
	}
}

func TestDeleteCleansOwnedHistoryAndLogs(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	_ = s.Put("service", "one", "project", 0, model.Service{ID: "one"})
	_ = s.Put("run", "run-one", "one", 0, model.Run{ID: "run-one"})
	s.Log("service", "one", "run-one", "error", "health", "failure")
	s.Log("connection", "shared", "", "info", "test", "keep")
	dir := filepath.Join(s.Dir, "logs", "services", "one")
	_ = os.MkdirAll(dir, 0700)
	_ = os.WriteFile(filepath.Join(dir, "container.log"), []byte("private log"), 0600)
	if err = s.DeleteService("one"); err != nil {
		t.Fatal(err)
	}
	s.Cleanup()
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("owned directory survives: %v", err)
	}
	logs, _ := s.Logs("one", "", 0)
	if len(logs) != 0 {
		t.Fatal("owned logs survive")
	}
	shared, _ := s.Logs("shared", "", 0)
	if len(shared) != 1 {
		t.Fatal("shared logs removed")
	}
}
