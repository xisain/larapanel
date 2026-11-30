package db

import (
	"path/filepath"
	"testing"
)

func TestOpenAndMigrate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "panel.db")
	conn, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	var fk int
	if err := conn.QueryRow(`PRAGMA foreign_keys;`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d (err=%v)", fk, err)
	}
	var mode string
	if err := conn.QueryRow(`PRAGMA journal_mode;`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q (err=%v)", mode, err)
	}

	expectedTables := []string{
		"users", "sessions", "settings", "sites", "site_envs",
		"site_env_revisions", "deployments", "databases", "queue_workers", "audit_logs",
	}
	for _, tbl := range expectedTables {
		var count int
		err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&count)
		if err != nil || count != 1 {
			t.Fatalf("missing table %s (count=%d, err=%v)", tbl, count, err)
		}
	}
}
