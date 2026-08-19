package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
)

// EnqueueNotificationTx 插入 pending 通知并回填 n.ID。
func (d *DB) EnqueueNotificationTx(tx *sql.Tx, n *domain.Notification) error {
	res, err := tx.ExecContext(context.Background(),
		`INSERT INTO notifications (order_id, phone, kind, body, status, attempts, next_retry_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		n.OrderID, n.Phone, n.Kind, n.Body, n.Status, n.Attempts,
		n.NextRetryAt.UTC().Format(time.RFC3339), n.CreatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	n.ID = id
	return nil
}

// ClaimDueNotifications 取 status=pending 且 next_retry_at<=now 的通知, 上限 limit。
func (d *DB) ClaimDueNotifications(ctx context.Context, now time.Time, limit int) ([]domain.Notification, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT id, order_id, phone, kind, body, status, attempts, next_retry_at, last_error, created_at, sent_at
		 FROM notifications
		 WHERE status = 'pending' AND next_retry_at <= ?
		 ORDER BY id
		 LIMIT ?`,
		now.UTC().Format(time.RFC3339), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notifs []domain.Notification
	for rows.Next() {
		var (
			n          domain.Notification
			nextRetry  string
			lastErr    sql.NullString
			created    string
			sentAt     sql.NullString
		)
		err := rows.Scan(&n.ID, &n.OrderID, &n.Phone, &n.Kind, &n.Body, &n.Status, &n.Attempts,
			&nextRetry, &lastErr, &created, &sentAt)
		if err != nil {
			return nil, err
		}
		n.NextRetryAt, err = time.Parse(time.RFC3339, nextRetry)
		if err != nil {
			return nil, err
		}
		n.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, err
		}
		if lastErr.Valid {
			n.LastError = lastErr.String
		}
		if sentAt.Valid {
			n.SentAt, err = time.Parse(time.RFC3339, sentAt.String)
			if err != nil {
				return nil, err
			}
		}
		notifs = append(notifs, n)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return notifs, nil
}

func (d *DB) MarkNotificationSent(ctx context.Context, id int64, at time.Time) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE notifications SET status = 'sent', sent_at = ? WHERE id = ?`,
		at.UTC().Format(time.RFC3339), id,
	)
	return err
}

// MarkNotificationFailed terminal=true 时置 status=failed(终态), 否则保持 pending 并更新重试信息。
func (d *DB) MarkNotificationFailed(ctx context.Context, id int64, attempts int, lastErr string, next time.Time, terminal bool) error {
	if terminal {
		_, err := d.conn.ExecContext(ctx,
			`UPDATE notifications SET status = 'failed', attempts = ?, last_error = ? WHERE id = ?`,
			attempts, lastErr, id,
		)
		return err
	}
	_, err := d.conn.ExecContext(ctx,
		`UPDATE notifications SET status = 'pending', attempts = ?, last_error = ?, next_retry_at = ? WHERE id = ?`,
		attempts, lastErr, next.UTC().Format(time.RFC3339), id,
	)
	return err
}

func (d *DB) CountNotifications(ctx context.Context, orderID int64, kind string) (int, error) {
	var n int
	err := d.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notifications WHERE order_id = ? AND kind = ?`,
		orderID, kind,
	).Scan(&n)
	return n, err
}

// LastNotificationAt 无记录返回零值时间。
func (d *DB) LastNotificationAt(ctx context.Context, orderID int64, kind string) (time.Time, error) {
	var ts sql.NullString
	err := d.conn.QueryRowContext(ctx,
		`SELECT created_at FROM notifications WHERE order_id = ? AND kind = ? ORDER BY id DESC LIMIT 1`,
		orderID, kind,
	).Scan(&ts)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	if !ts.Valid {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, ts.String)
}

func (d *DB) ListNotifications(ctx context.Context, orderID int64) ([]domain.Notification, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT id, order_id, phone, kind, body, status, attempts, next_retry_at, last_error, created_at, sent_at
		 FROM notifications WHERE order_id = ? ORDER BY id`,
		orderID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notifs []domain.Notification
	for rows.Next() {
		var (
			n         domain.Notification
			nextRetry string
			lastErr   sql.NullString
			created   string
			sentAt    sql.NullString
		)
		err := rows.Scan(&n.ID, &n.OrderID, &n.Phone, &n.Kind, &n.Body, &n.Status, &n.Attempts,
			&nextRetry, &lastErr, &created, &sentAt)
		if err != nil {
			return nil, err
		}
		n.NextRetryAt, err = time.Parse(time.RFC3339, nextRetry)
		if err != nil {
			return nil, err
		}
		n.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, err
		}
		if lastErr.Valid {
			n.LastError = lastErr.String
		}
		if sentAt.Valid {
			n.SentAt, err = time.Parse(time.RFC3339, sentAt.String)
			if err != nil {
				return nil, err
			}
		}
		notifs = append(notifs, n)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return notifs, nil
}

// ListShelvedOverdueOrders 全部 items 均 shelved 且 promised_at < before 的订单(jobs 超期扫描用)。
func (d *DB) ListShelvedOverdueOrders(ctx context.Context, before time.Time) ([]domain.Order, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT o.id, o.ticket_no, o.customer_id, o.staff_id, o.urgent, o.status, o.discount_kind, o.discount_value,
			o.subtotal_cents, o.total_cents, o.promised_at, o.picked_at, o.canceled_at, o.created_at
		 FROM orders o
		 WHERE o.status = 'open'
		   AND o.promised_at < ?
		   AND NOT EXISTS (
		       SELECT 1 FROM order_items oi WHERE oi.order_id = o.id AND oi.status != 'shelved'
		   )`,
		before.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []domain.Order
	for rows.Next() {
		var (
			o          domain.Order
			urgent     int
			pickedAt   sql.NullString
			canceledAt sql.NullString
			promised   string
			created    string
		)
		err := rows.Scan(&o.ID, &o.TicketNo, &o.CustomerID, &o.StaffID, &urgent, &o.Status,
			&o.DiscountKind, &o.DiscountValue, &o.SubtotalCents, &o.TotalCents,
			&promised, &pickedAt, &canceledAt, &created)
		if err != nil {
			return nil, err
		}
		o.Urgent = urgent == 1
		o.PromisedAt, err = time.Parse(time.RFC3339, promised)
		if err != nil {
			return nil, err
		}
		o.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, err
		}
		if pickedAt.Valid {
			o.PickedAt, err = time.Parse(time.RFC3339, pickedAt.String)
			if err != nil {
				return nil, err
			}
		}
		if canceledAt.Valid {
			o.CanceledAt, err = time.Parse(time.RFC3339, canceledAt.String)
			if err != nil {
				return nil, err
			}
		}
		orders = append(orders, o)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return orders, nil
}
