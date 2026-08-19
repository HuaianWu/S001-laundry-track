// Package report 日结统计。
package report

import (
	"context"
	"time"

	"github.com/godaily/laundry-track/internal/repo"
)

type CategoryStat struct {
	Name         string
	Items        int
	RevenueCents int64 // 按件价合计
}

type DayReport struct {
	Day                string
	Orders             int     // 当日 picked 的 completed 订单数
	Items              int
	RevenueCents       int64   // 当日 completed 订单 total_cents 合计
	ByCategory         []CategoryStat
	AvgTurnaroundHours float64 // created→picked 平均小时
}

// Build day 格式 2006-01-02, 按 loc 时区界定当日(以 picked_at 归属)。
func Build(ctx context.Context, db *repo.DB, day string, loc *time.Location) (*DayReport, error) {
	agg, err := db.AggregateDay(ctx, day, loc)
	if err != nil {
		return nil, err
	}

	r := &DayReport{
		Day:                day,
		Orders:             agg.Orders,
		Items:              agg.Items,
		RevenueCents:       agg.RevenueCents,
		AvgTurnaroundHours: agg.AvgTurnaroundHours,
	}

	if len(agg.ByCategory) > 0 {
		r.ByCategory = make([]CategoryStat, len(agg.ByCategory))
		for i, c := range agg.ByCategory {
			r.ByCategory[i] = CategoryStat{
				Name:         c.Name,
				Items:        c.Items,
				RevenueCents: c.RevenueCents,
			}
		}
	}

	return r, nil
}
