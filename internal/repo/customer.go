package repo

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
)

// UpsertCustomerByPhone 按手机号 upsert(存在则更新 name), 返回完整实体。
func (d *DB) UpsertCustomerByPhone(ctx context.Context, name, phone string) (*domain.Customer, error) {
	// 先尝试插入
	res, err := d.conn.ExecContext(ctx,
		`INSERT INTO customers (name, phone, created_at) VALUES (?, ?, ?)`,
		name, phone, time.Now().UTC().Format(time.RFC3339),
	)
	if err == nil {
		id, _ := res.LastInsertId()
		return &domain.Customer{
			ID:        id,
			Name:      name,
			Phone:     phone,
			CreatedAt: time.Now().UTC(),
		}, nil
	}

	// 插入失败(可能唯一约束冲突), 尝试更新
	_, err = d.conn.ExecContext(ctx,
		`UPDATE customers SET name = ? WHERE phone = ?`,
		name, phone,
	)
	if err != nil {
		return nil, err
	}

	// 获取更新后的记录
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, name, phone, note, created_at FROM customers WHERE phone = ?`,
		phone,
	)
	var (
		c       domain.Customer
		created string
	)
	err = row.Scan(&c.ID, &c.Name, &c.Phone, &c.Note, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt, err = time.Parse(time.RFC3339, created)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) GetCustomer(ctx context.Context, id int64) (*domain.Customer, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, name, phone, note, created_at FROM customers WHERE id = ?`,
		id,
	)
	var (
		c       domain.Customer
		created string
	)
	err := row.Scan(&c.ID, &c.Name, &c.Phone, &c.Note, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt, err = time.Parse(time.RFC3339, created)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// SearchCustomers kw 匹配姓名或手机号子串; 返回列表与总数。
func (d *DB) SearchCustomers(ctx context.Context, kw string, page, perPage int) ([]domain.Customer, int, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}

	var (
		whereClause string
		args        []interface{}
	)

	if kw != "" {
		whereClause = `WHERE name LIKE ? OR phone LIKE ?`
		like := "%" + kw + "%"
		args = append(args, like, like)
	} else {
		whereClause = `WHERE 1=1`
	}

	// 查询总数
	countQuery := `SELECT COUNT(*) FROM customers ` + whereClause
	var total int
	err := d.conn.QueryRowContext(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	// 查询列表
	offset := (page - 1) * perPage
	listQuery := `SELECT id, name, phone, note, created_at FROM customers ` + whereClause + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	listArgs := append(args, perPage, offset)

	rows, err := d.conn.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var customers []domain.Customer
	for rows.Next() {
		var (
			c       domain.Customer
			created string
		)
		err := rows.Scan(&c.ID, &c.Name, &c.Phone, &c.Note, &created)
		if err != nil {
			return nil, 0, err
		}
		c.CreatedAt, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return nil, 0, err
		}
		customers = append(customers, c)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}

	return customers, total, nil
}
