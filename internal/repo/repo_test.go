package repo

import (
	"context"
	"path/filepath"
	"testing"
)

// AC-13: 迁移幂等(同一路径两次 Open 均成功) + 11 张业务表齐全。
func TestOpenIdempotentMigrations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db1, err := Open(path)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := db1.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	db2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer db2.Close()

	tables := []string{"staff", "customers", "categories", "fabrics", "addons", "orders",
		"order_items", "item_addons", "status_logs", "notifications", "sessions"}
	for _, name := range tables {
		var n int
		err := db2.Conn().QueryRowContext(context.Background(),
			`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
		if err != nil {
			t.Fatalf("query sqlite_master: %v", err)
		}
		if n != 1 {
			t.Errorf("table %s missing", name)
		}
	}
}
