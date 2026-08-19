package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
)

// CreateStaff 插入并回填 s.ID。
func (d *DB) CreateStaff(ctx context.Context, s *domain.Staff) error {
	res, err := d.conn.ExecContext(ctx,
		`INSERT INTO staff (name, phone, password_hash, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		s.Name, s.Phone, s.PasswordHash, s.Role, s.CreatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	s.ID = id
	return nil
}

// GetStaffByPhone 未找到返回 domain.ErrNotFound。
func (d *DB) GetStaffByPhone(ctx context.Context, phone string) (*domain.Staff, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, name, phone, password_hash, role, created_at FROM staff WHERE phone = ?`,
		phone,
	)
	var (
		s       domain.Staff
		created string
	)
	err := row.Scan(&s.ID, &s.Name, &s.Phone, &s.PasswordHash, &s.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.CreatedAt, err = time.Parse(time.RFC3339, created)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) GetStaff(ctx context.Context, id int64) (*domain.Staff, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, name, phone, password_hash, role, created_at FROM staff WHERE id = ?`,
		id,
	)
	var (
		s       domain.Staff
		created string
	)
	err := row.Scan(&s.ID, &s.Name, &s.Phone, &s.PasswordHash, &s.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.CreatedAt, err = time.Parse(time.RFC3339, created)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// CountStaff 用于首次启动判断是否需要种子 owner。
func (d *DB) CountStaff(ctx context.Context) (int, error) {
	var n int
	err := d.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM staff`).Scan(&n)
	return n, err
}
