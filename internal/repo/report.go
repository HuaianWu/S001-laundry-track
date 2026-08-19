package repo

import (
	"context"
	"time"
)

type CategoryAgg struct {
	Name         string
	Items        int
	RevenueCents int64 // 按件价合计
}

type DayAgg struct {
	Orders             int   // 当日(本地时区) picked 的 completed 订单数
	Items              int
	RevenueCents       int64 // 当日 completed 订单 total 合计
	ByCategory         []CategoryAgg
	AvgTurnaroundHours float64 // created→picked 平均小时数
}

// AggregateDay day 格式 2006-01-02, 按 loc 时区界定当日。
func (d *DB) AggregateDay(ctx context.Context, day string, loc *time.Location) (DayAgg, error) {
	var agg DayAgg

	// 计算当日在 loc 时区的起止时间(UTC)
	start, err := time.ParseInLocation("2006-01-02", day, loc)
	if err != nil {
		return agg, err
	}
	end := start.Add(24 * time.Hour)

	startUTC := start.UTC().Format(time.RFC3339)
	endUTC := end.UTC().Format(time.RFC3339)

	// 查询当日 completed 订单
	rows, err := d.conn.QueryContext(ctx,
		`SELECT o.id, o.total_cents, o.created_at, o.picked_at
		 FROM orders o
		 WHERE o.status = 'completed'
		   AND o.picked_at >= ?
		   AND o.picked_at < ?`,
		startUTC, endUTC,
	)
	if err != nil {
		return agg, err
	}
	defer rows.Close()

	type orderInfo struct {
		id      int64
		total   int64
		created time.Time
		picked  time.Time
	}
	var orderInfos []orderInfo

	for rows.Next() {
		var (
			oi      orderInfo
			created string
			picked  string
		)
		err := rows.Scan(&oi.id, &oi.total, &created, &picked)
		if err != nil {
			return agg, err
		}
		oi.created, err = time.Parse(time.RFC3339, created)
		if err != nil {
			return agg, err
		}
		oi.picked, err = time.Parse(time.RFC3339, picked)
		if err != nil {
			return agg, err
		}
		orderInfos = append(orderInfos, oi)
	}
	if err = rows.Err(); err != nil {
		return agg, err
	}

	agg.Orders = len(orderInfos)
	for _, oi := range orderInfos {
		agg.RevenueCents += oi.total
		agg.AvgTurnaroundHours += oi.picked.Sub(oi.created).Hours()
	}
	if agg.Orders > 0 {
		agg.AvgTurnaroundHours /= float64(agg.Orders)
	}

	// 统计当日 completed 订单的件数与品类聚合
	if len(orderInfos) > 0 {
		// 件数
		var itemCount int
		err = d.conn.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM order_items WHERE order_id IN (SELECT id FROM orders WHERE status = 'completed' AND picked_at >= ? AND picked_at < ?)`,
			startUTC, endUTC,
		).Scan(&itemCount)
		if err != nil {
			return agg, err
		}
		agg.Items = itemCount

		// 品类聚合
		catRows, err := d.conn.QueryContext(ctx,
			`SELECT c.name, COUNT(*) as item_count, COALESCE(SUM(oi.price_cents), 0) as revenue
			 FROM order_items oi
			 JOIN orders o ON oi.order_id = o.id
			 JOIN categories c ON oi.category_id = c.id
			 WHERE o.status = 'completed'
			   AND o.picked_at >= ?
			   AND o.picked_at < ?
			 GROUP BY c.name
			 ORDER BY c.name`,
			startUTC, endUTC,
		)
		if err != nil {
			return agg, err
		}
		defer catRows.Close()

		for catRows.Next() {
			var ca CategoryAgg
			err := catRows.Scan(&ca.Name, &ca.Items, &ca.RevenueCents)
			if err != nil {
				return agg, err
			}
			agg.ByCategory = append(agg.ByCategory, ca)
		}
		if err = catRows.Err(); err != nil {
			return agg, err
		}
	}

	return agg, nil
}
