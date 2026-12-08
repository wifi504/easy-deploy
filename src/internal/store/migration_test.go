package store

import (
	"errors"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestSchemaTwoRemovesNotificationDataAndPreservesConnections(t *testing.T) {
	dir := t.TempDir()
	database, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Put("notification", "old-target", "", 0, map[string]string{"secret": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := database.Put("connection", "gitea", "", 0, model.Connection{ID: "gitea", Token: "keep"}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.DB.Exec("CREATE TABLE outbox(id INTEGER); CREATE TABLE threads(id TEXT); PRAGMA user_version=1"); err != nil {
		t.Fatal(err)
	}
	if err := database.DB.Close(); err != nil {
		t.Fatal(err)
	}
	database, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer database.DB.Close()
	var schema, obsoleteTables int
	_ = database.DB.QueryRow("PRAGMA user_version").Scan(&schema)
	_ = database.DB.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('outbox','threads')").Scan(&obsoleteTables)
	var removed map[string]string
	if !errors.Is(database.Get("notification", "old-target", &removed), ErrNotFound) || obsoleteTables != 0 || schema != 2 {
		t.Fatal("obsolete notification state survived schema migration")
	}
	var connection model.Connection
	if err := database.Get("connection", "gitea", &connection); err != nil || connection.Token != "keep" {
		t.Fatal("migration lost the retained connection", err)
	}
}
