package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/godaily/laundry-track/internal/domain"
)

func (d *DB) ListCategories(ctx context.Context, activeOnly bool) ([]domain.Category, error) {
	query := `SELECT id, name, base_price_cents, est_hours, active FROM categories`
	if activeOnly {
		query += ` WHERE active = 1`
	}
	query += ` ORDER BY id`

	rows, err := d.conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cats []domain.Category
	for rows.Next() {
		var c domain.Category
		var active int
		err := rows.Scan(&c.ID, &c.Name, &c.BasePriceCents, &c.EstHours, &active)
		if err != nil {
			return nil, err
		}
		c.Active = active == 1
		cats = append(cats, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return cats, nil
}

func (d *DB) ListFabrics(ctx context.Context) ([]domain.Fabric, error) {
	rows, err := d.conn.QueryContext(ctx, `SELECT id, name, coeff FROM fabrics ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var fabrics []domain.Fabric
	for rows.Next() {
		var f domain.Fabric
		err := rows.Scan(&f.ID, &f.Name, &f.Coeff)
		if err != nil {
			return nil, err
		}
		fabrics = append(fabrics, f)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return fabrics, nil
}

func (d *DB) ListAddons(ctx context.Context, activeOnly bool) ([]domain.Addon, error) {
	query := `SELECT id, name, price_cents, active FROM addons`
	if activeOnly {
		query += ` WHERE active = 1`
	}
	query += ` ORDER BY id`

	rows, err := d.conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var addons []domain.Addon
	for rows.Next() {
		var a domain.Addon
		var active int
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

func (d *DB) GetCategory(ctx context.Context, id int64) (*domain.Category, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, name, base_price_cents, est_hours, active FROM categories WHERE id = ?`,
		id,
	)
	var (
		c      domain.Category
		active int
	)
	err := row.Scan(&c.ID, &c.Name, &c.BasePriceCents, &c.EstHours, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Active = active == 1
	return &c, nil
}

func (d *DB) GetFabric(ctx context.Context, id int64) (*domain.Fabric, error) {
	row := d.conn.QueryRowContext(ctx,
		`SELECT id, name, coeff FROM fabrics WHERE id = ?`,
		id,
	)
	var f domain.Fabric
	err := row.Scan(&f.ID, &f.Name, &f.Coeff)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// ListAddonsByIDs 任一 id 不存在返回 domain.ErrNotFound。
func (d *DB) ListAddonsByIDs(ctx context.Context, ids []int64) ([]domain.Addon, error) {
	if len(ids) == 0 {
		return []domain.Addon{}, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}

	query := fmt.Sprintf(`SELECT id, name, price_cents, active FROM addons WHERE id IN (%s)`, strings.Join(placeholders, ","))
	rows, err := d.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var addons []domain.Addon
	for rows.Next() {
		var a domain.Addon
		var active int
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

	if len(addons) != len(ids) {
		return nil, domain.ErrNotFound
	}

	return addons, nil
}

// SaveCategory ID==0 插入(回填 ID), 否则更新。SaveFabric/SaveAddon 同理。
func (d *DB) SaveCategory(ctx context.Context, c *domain.Category) error {
	if c.ID == 0 {
		res, err := d.conn.ExecContext(ctx,
			`INSERT INTO categories (name, base_price_cents, est_hours, active) VALUES (?, ?, ?, ?)`,
			c.Name, c.BasePriceCents, c.EstHours, c.Active,
		)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		c.ID = id
		return nil
	}

	_, err := d.conn.ExecContext(ctx,
		`UPDATE categories SET name = ?, base_price_cents = ?, est_hours = ?, active = ? WHERE id = ?`,
		c.Name, c.BasePriceCents, c.EstHours, c.Active, c.ID,
	)
	return err
}

func (d *DB) SaveFabric(ctx context.Context, f *domain.Fabric) error {
	if f.ID == 0 {
		res, err := d.conn.ExecContext(ctx,
			`INSERT INTO fabrics (name, coeff) VALUES (?, ?)`,
			f.Name, f.Coeff,
		)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		f.ID = id
		return nil
	}

	_, err := d.conn.ExecContext(ctx,
		`UPDATE fabrics SET name = ?, coeff = ? WHERE id = ?`,
		f.Name, f.Coeff, f.ID,
	)
	return err
}

func (d *DB) SaveAddon(ctx context.Context, a *domain.Addon) error {
	if a.ID == 0 {
		res, err := d.conn.ExecContext(ctx,
			`INSERT INTO addons (name, price_cents, active) VALUES (?, ?, ?)`,
			a.Name, a.PriceCents, a.Active,
		)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		a.ID = id
		return nil
	}

	_, err := d.conn.ExecContext(ctx,
		`UPDATE addons SET name = ?, price_cents = ?, active = ? WHERE id = ?`,
		a.Name, a.PriceCents, a.Active, a.ID,
	)
	return err
}
