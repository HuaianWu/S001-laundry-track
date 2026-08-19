package repo

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
)

type OrderFilter struct {
	Status  string // 空=全部
	Kw      string // 匹配 ticket_no 或顾客手机尾号
	Page    int    // 从 1 起
	PerPage int
}

// CreateOrderTx 插入订单+全部 items+item_addons 快照+每件首条 status_log(""→received),
// 回填 o.ID 与各 item.ID。任一 FK 不满足即返回错误(由外层事务回滚)。
func (d *DB) CreateOrderTx(tx *sql.Tx, o *domain.Order) error {
	res, err := tx.ExecContext(context.Background(),
		`INSERT INTO orders (ticket_no, customer_id, staff_id, urgent, status, discount_kind, discount_value, subtotal_cents, total_cents, promised_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.TicketNo, o.CustomerID, o.StaffID, o.Urgent, o.Status, o.DiscountKind, o.DiscountValue,
		o.SubtotalCents, o.TotalCents, o.PromisedAt.UTC().Format(time.RFC3339), o.CreatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	o.ID = id

	for i := range o.Items {
		it := &o.Items[i]
		res, err := tx.ExecContext(context.Background(),
			`INSERT INTO order_items (order_id, tag_no, category_id, fabric_id, color, flaw_note, price_cents, status, shelf_code, rework_count)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			o.ID, it.TagNo, it.CategoryID, it.FabricID, it.Color, it.FlawNote, it.PriceCents, it.Status, it.ShelfCode, it.ReworkCount,
		)
		if err != nil {
			return err
		}
		itemID, err := res.LastInsertId()
		if err != nil {
			return err
		}
		it.ID = itemID

		for _, a := range it.Addons {
			if _, err := tx.ExecContext(context.Background(),
				`INSERT INTO item_addons (item_id, addon_id, price_cents) VALUES (?, ?, ?)`,
				itemID, a.ID, a.PriceCents,
			); err != nil {
				return err
			}
		}

		if _, err := tx.ExecContext(context.Background(),
			`INSERT INTO status_logs (item_id, from_status, to_status, staff_id, note, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			itemID, "", it.Status, o.StaffID, "", o.CreatedAt.UTC().Format(time.RFC3339),
		); err != nil {
			return err
		}
	}
	return nil
}

// GetOrderByTicket 返回含 Items(含 Addons)的完整订单; 未找到返回 domain.ErrNotFound。
func (d *DB) GetOrderByTicket(ctx context.Context, ticketNo string) (*domain.Order, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, ticket_no, customer_id, staff_id, urgent, status, discount_kind, discount_value, subtotal_cents, total_cents, promised_at, picked_at, canceled_at, created_at
		 FROM orders WHERE ticket_no = ?`,
		ticketNo,
	)
	var (
		o          domain.Order
		urgent     int
		pickedAt   sql.NullString
		canceledAt sql.NullString
		promised   string
		created    string
	)
	err := row.Scan(&o.ID, &o.TicketNo, &o.CustomerID, &o.StaffID, &urgent, &o.Status, &o.DiscountKind, &o.DiscountValue,
		&o.SubtotalCents, &o.TotalCents, &promised, &pickedAt, &canceledAt, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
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

	items, err := d.ListItemsByOrder(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	o.Items = items
	return &o, nil
}

func (d *DB) GetItemByTag(ctx context.Context, tagNo string) (*domain.Item, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, order_id, tag_no, category_id, fabric_id, color, flaw_note, price_cents, status, shelf_code, rework_count
		 FROM order_items WHERE tag_no = ?`,
		tagNo,
	)
	var (
		it     domain.Item
		status string
	)
	err := row.Scan(&it.ID, &it.OrderID, &it.TagNo, &it.CategoryID, &it.FabricID, &it.Color, &it.FlawNote,
		&it.PriceCents, &status, &it.ShelfCode, &it.ReworkCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	it.Status = domain.ItemStatus(status)

	addons, err := d.ListAddonsByItem(ctx, it.ID)
	if err != nil {
		return nil, err
	}
	it.Addons = addons
	return &it, nil
}

func (d *DB) ListOrders(ctx context.Context, f OrderFilter) ([]domain.Order, int, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 20
	}

	var (
		whereClauses []string
		args         []interface{}
	)

	if f.Status != "" {
		whereClauses = append(whereClauses, `o.status = ?`)
		args = append(args, f.Status)
	}

	if f.Kw != "" {
		whereClauses = append(whereClauses, `(o.ticket_no LIKE ? OR c.phone LIKE ?)`)
		like := "%" + f.Kw + "%"
		args = append(args, like, like)
	}

	whereClause := ""
	if len(whereClauses) > 0 {
		whereClause = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	countQuery := `SELECT COUNT(*) FROM orders o JOIN customers c ON o.customer_id = c.id` + whereClause
	var total int
	err := d.conn.QueryRowContext(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	offset := (f.Page - 1) * f.PerPage
	listQuery := `SELECT o.id, o.ticket_no, o.customer_id, o.staff_id, o.urgent, o.status, o.discount_kind, o.discount_value,
		o.subtotal_cents, o.total_cents, o.promised_at, o.picked_at, o.canceled_at, o.created_at
		FROM orders o JOIN customers c ON o.customer_id = c.id` + whereClause + ` ORDER BY o.id DESC LIMIT ? OFFSET ?`
	listArgs := append(args, f.PerPage, offset)

	rows, err := d.conn.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, err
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
		err := rows.Scan(&o.ID, &o.TicketNo, &o.CustomerID, &o.StaffID, &urgent, &o.Status, &o.DiscountKind, &o.DiscountValue,
			&o.SubtotalCents, &o.TotalCents, &promised, &pickedAt, &canceledAt, &created)
		if err != nil {
			return nil, 0, err
		}
		o.Urgent = urgent == 1
		o.PromisedAt, err = time.Parse(time.RFC3339, promised)
		if err != nil {
			return nil, 0, err
		}
		o.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, 0, err
		}
		if pickedAt.Valid {
			o.PickedAt, err = time.Parse(time.RFC3339, pickedAt.String)
			if err != nil {
				return nil, 0, err
			}
		}
		if canceledAt.Valid {
			o.CanceledAt, err = time.Parse(time.RFC3339, canceledAt.String)
			if err != nil {
				return nil, 0, err
			}
		}
		orders = append(orders, o)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}

	return orders, total, nil
}

// UpdateItemStatusTx 更新状态/货位/返工计数并写 status_log。
func (d *DB) UpdateItemStatusTx(tx *sql.Tx, itemID int64, from, to domain.ItemStatus, staffID int64, note, shelfCode string, reworkDelta int) error {
	_, err := tx.ExecContext(context.Background(),
		`UPDATE order_items SET status = ?, shelf_code = ?, rework_count = rework_count + ? WHERE id = ?`,
		to, shelfCode, reworkDelta, itemID,
	)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(context.Background(),
		`INSERT INTO status_logs (item_id, from_status, to_status, staff_id, note, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		itemID, from, to, staffID, note, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

func (d *DB) SetOrderCompletedTx(tx *sql.Tx, orderID int64, at time.Time) error {
	_, err := tx.ExecContext(context.Background(),
		`UPDATE orders SET status = ?, picked_at = ? WHERE id = ?`,
		domain.OrderCompleted, at.UTC().Format(time.RFC3339), orderID,
	)
	return err
}

func (d *DB) SetOrderCanceledTx(tx *sql.Tx, orderID int64, at time.Time) error {
	_, err := tx.ExecContext(context.Background(),
		`UPDATE orders SET status = ?, canceled_at = ? WHERE id = ?`,
		domain.OrderCanceled, at.UTC().Format(time.RFC3339), orderID,
	)
	return err
}

// ListItemsByOrderTx 在事务内查询订单下所有 items 及其 addons 快照。
func (d *DB) ListItemsByOrderTx(tx *sql.Tx, orderID int64) ([]domain.Item, error) {
	query := `SELECT id, order_id, tag_no, category_id, fabric_id, color, flaw_note, price_cents, status, shelf_code, rework_count
	 FROM order_items WHERE order_id = ? ORDER BY id`
	args := []interface{}{orderID}

	rows, err := tx.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.Item
	for rows.Next() {
		var (
			it     domain.Item
			status string
		)
		err := rows.Scan(&it.ID, &it.OrderID, &it.TagNo, &it.CategoryID, &it.FabricID, &it.Color, &it.FlawNote,
			&it.PriceCents, &status, &it.ShelfCode, &it.ReworkCount)
		if err != nil {
			return nil, err
		}
		it.Status = domain.ItemStatus(status)
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	for i := range items {
		addonRows, err := tx.QueryContext(context.Background(),
			`SELECT a.id, a.name, ia.price_cents, a.active FROM item_addons ia JOIN addons a ON ia.addon_id = a.id WHERE ia.item_id = ?`,
			items[i].ID,
		)
		if err != nil {
			return nil, err
		}
		var addons []domain.Addon
		for addonRows.Next() {
			var (
				a      domain.Addon
				active int
			)
			err := addonRows.Scan(&a.ID, &a.Name, &a.PriceCents, &active)
			if err != nil {
				addonRows.Close()
				return nil, err
			}
			a.Active = active == 1
			addons = append(addons, a)
		}
		if err = addonRows.Err(); err != nil {
			addonRows.Close()
			return nil, err
		}
		addonRows.Close()
		items[i].Addons = addons
	}
	return items, nil
}

// ListItemsByOrder 非事务查询订单下所有 items 及其 addons 快照。
func (d *DB) ListItemsByOrder(ctx context.Context, orderID int64) ([]domain.Item, error) {
	query := `SELECT id, order_id, tag_no, category_id, fabric_id, color, flaw_note, price_cents, status, shelf_code, rework_count
	 FROM order_items WHERE order_id = ? ORDER BY id`
	args := []interface{}{orderID}

	rows, err := d.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.Item
	for rows.Next() {
		var (
			it     domain.Item
			status string
		)
		err := rows.Scan(&it.ID, &it.OrderID, &it.TagNo, &it.CategoryID, &it.FabricID, &it.Color, &it.FlawNote,
			&it.PriceCents, &status, &it.ShelfCode, &it.ReworkCount)
		if err != nil {
			return nil, err
		}
		it.Status = domain.ItemStatus(status)
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	for i := range items {
		addonRows, err := d.conn.QueryContext(ctx,
			`SELECT a.id, a.name, ia.price_cents, a.active FROM item_addons ia JOIN addons a ON ia.addon_id = a.id WHERE ia.item_id = ?`,
			items[i].ID,
		)
		if err != nil {
			return nil, err
		}
		var addons []domain.Addon
		for addonRows.Next() {
			var (
				a      domain.Addon
				active int
			)
			err := addonRows.Scan(&a.ID, &a.Name, &a.PriceCents, &active)
			if err != nil {
				addonRows.Close()
				return nil, err
			}
			a.Active = active == 1
			addons = append(addons, a)
		}
		if err = addonRows.Err(); err != nil {
			addonRows.Close()
			return nil, err
		}
		addonRows.Close()
		items[i].Addons = addons
	}
	return items, nil
}

func (d *DB) ListStatusLogs(ctx context.Context, itemID int64) ([]domain.StatusLog, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT id, item_id, from_status, to_status, staff_id, note, created_at FROM status_logs WHERE item_id = ? ORDER BY id`,
		itemID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []domain.StatusLog
	for rows.Next() {
		var (
			l       domain.StatusLog
			from    string
			to      string
			created string
		)
		err := rows.Scan(&l.ID, &l.ItemID, &from, &to, &l.StaffID, &l.Note, &created)
		if err != nil {
			return nil, err
		}
		l.FromStatus = domain.ItemStatus(from)
		l.ToStatus = domain.ItemStatus(to)
		l.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return logs, nil
}

// CountItemsByStatus 工作台/看板统计。
func (d *DB) CountItemsByStatus(ctx context.Context) (map[domain.ItemStatus]int, error) {
	rows, err := d.conn.QueryContext(ctx, `SELECT status, COUNT(*) FROM order_items GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[domain.ItemStatus]int)
	for rows.Next() {
		var (
			status string
			count  int
		)
		err := rows.Scan(&status, &count)
		if err != nil {
			return nil, err
		}
		counts[domain.ItemStatus(status)] = count
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

func (d *DB) ListItemsByStatus(ctx context.Context, st domain.ItemStatus) ([]domain.Item, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT id, order_id, tag_no, category_id, fabric_id, color, flaw_note, price_cents, status, shelf_code, rework_count
		 FROM order_items WHERE status = ? ORDER BY id`,
		st,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []domain.Item
	for rows.Next() {
		var (
			it     domain.Item
			status string
		)
		err := rows.Scan(&it.ID, &it.OrderID, &it.TagNo, &it.CategoryID, &it.FabricID, &it.Color, &it.FlawNote,
			&it.PriceCents, &status, &it.ShelfCode, &it.ReworkCount)
		if err != nil {
			return nil, err
		}
		it.Status = domain.ItemStatus(status)
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}

	for i := range items {
		addons, err := d.ListAddonsByItem(ctx, items[i].ID)
		if err != nil {
			return nil, err
		}
		items[i].Addons = addons
	}
	return items, nil
}

// ListAddonsByItem 返回指定 item 的 addons 快照。
func (d *DB) ListAddonsByItem(ctx context.Context, itemID int64) ([]domain.Addon, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT a.id, a.name, ia.price_cents, a.active FROM item_addons ia JOIN addons a ON ia.addon_id = a.id WHERE ia.item_id = ?`,
		itemID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var addons []domain.Addon
	for rows.Next() {
		var (
			a      domain.Addon
			active int
		)
		err := rows.Scan(&a.ID, &a.Name, &a.PriceCents, &active)
		if err != nil {
			return nil, err
		}
		a.Active = active == 1
		addons = append(addons, a)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return addons, nil
}
