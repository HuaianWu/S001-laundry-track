package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
)

func (d *DB) CreateSession(ctx context.Context, s *domain.Session) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO sessions (token, staff_id, expires_at) VALUES (?, ?, ?)`,
		s.Token, s.StaffID, s.ExpiresAt.UTC().Format(time.RFC3339),
	)
	return err
}

// GetSession 不存在返回 domain.ErrNotFound。不做过期判断(由 service.Auth 用注入时钟判断)。
func (d *DB) GetSession(ctx context.Context, token string) (*domain.Session, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT token, staff_id, expires_at FROM sessions WHERE token = ?`,
		token,
	)
	var (
		s        domain.Session
		expires  string
	)
	err := row.Scan(&s.Token, &s.StaffID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	s.ExpiresAt, err = time.Parse(time.RFC3339, expires)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) DeleteSession(ctx context.Context, token string) error {
	_, err := d.conn.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token)
	return err
}

func (d *DB) DeleteExpiredSessions(ctx context.Context, now time.Time) (int, error) {
	res, err := d.conn.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}
