// Package repo SQLite 访问、迁移与事务。启动时按文件名序幂等执行 migrations/*.sql,
// 版本记录于 schema_migrations 表(由 Open 自建, 不在迁移文件内)。
package repo

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type DB struct {
	conn *sql.DB
}

// Open 打开数据库并设置 PRAGMA(foreign_keys=ON, busy_timeout=5000, journal_mode=WAL),
// 随后幂等执行迁移。
func Open(path string) (*DB, error) {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// 限制连接数以避免 SQLite 锁竞争
	conn.SetMaxOpenConns(1)

	// 设置 PRAGMA
	if _, err := conn.Exec("PRAGMA foreign_keys=ON"); err != nil {
		conn.Close()
		return nil, fmt.Errorf("pragma foreign_keys: %w", err)
	}
	if _, err := conn.Exec("PRAGMA busy_timeout=5000"); err != nil {
		conn.Close()
		return nil, fmt.Errorf("pragma busy_timeout: %w", err)
	}
	if _, err := conn.Exec("PRAGMA journal_mode=WAL"); err != nil {
		conn.Close()
		return nil, fmt.Errorf("pragma journal_mode: %w", err)
	}

	db := &DB{conn: conn}

	// 创建 schema_migrations 表
	if _, err := conn.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY)`); err != nil {
		conn.Close()
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}

	// 获取已应用的迁移版本
	applied := make(map[string]bool)
	rows, err := conn.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("query schema_migrations: %w", err)
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			conn.Close()
			return nil, fmt.Errorf("scan schema_migrations: %w", err)
		}
		applied[v] = true
	}
	rows.Close()

	// 读取迁移文件
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("read migrations dir: %w", err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	for _, fname := range files {
		version := strings.TrimSuffix(fname, ".sql")
		if applied[version] {
			continue
		}

		content, err := migrationsFS.ReadFile(filepath.Join("migrations", fname))
		if err != nil {
			conn.Close()
			return nil, fmt.Errorf("read migration %s: %w", fname, err)
		}

		// 执行迁移
		if _, err := conn.Exec(string(content)); err != nil {
			conn.Close()
			return nil, fmt.Errorf("execute migration %s: %w", fname, err)
		}

		// 记录版本
		if _, err := conn.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
			conn.Close()
			return nil, fmt.Errorf("record migration %s: %w", fname, err)
		}
	}

	return db, nil
}

func (d *DB) Close() error {
	return d.conn.Close()
}

// Conn 暴露底层连接(healthz 与测试用)。
func (d *DB) Conn() *sql.DB {
	return d.conn
}

// Tx 在单个事务内执行 fn; fn 返回错误则回滚并透传该错误。
func (d *DB) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := d.conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}

	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}

	return tx.Commit()
}
