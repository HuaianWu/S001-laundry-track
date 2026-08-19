// Package jobs 后台定时任务。
package jobs

import (
	"context"
	"database/sql"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/repo"
)

// ScanOverdueOnce 执行一轮超期扫描, 返回新入队 overdue 通知数。规则(UC-07):
// 订单全部件 shelved 且 now > promised_at+72h; 距该单上次 overdue 通知 >48h; 每单上限 3 条。
func ScanOverdueOnce(ctx context.Context, db *repo.DB, now time.Time) (int, error) {
	orders, err := db.ListShelvedOverdueOrders(ctx, now.Add(-72*time.Hour))
	if err != nil {
		return 0, err
	}

	count := 0
	for _, o := range orders {
		// 检查该订单 overdue 通知数量是否已达上限
		n, err := db.CountNotifications(ctx, o.ID, "overdue")
		if err != nil {
			return count, err
		}
		if n >= 3 {
			continue
		}

		// 检查距上次 overdue 通知是否超过 48h
		lastAt, err := db.LastNotificationAt(ctx, o.ID, "overdue")
		if err != nil {
			return count, err
		}
		if !lastAt.IsZero() && now.Sub(lastAt) <= 48*time.Hour {
			continue
		}

		// 入队 overdue 通知
		notif := &domain.Notification{
			OrderID:     o.ID,
			Phone:       "", // 由 service 层或后续填充, 此处仅占位
			Kind:        "overdue",
			Body:        "您的衣物已超期未取, 请尽快到店领取。",
			Status:      "pending",
			Attempts:    0,
			NextRetryAt: now,
			CreatedAt:   now,
		}

		err = db.Tx(ctx, func(tx *sql.Tx) error {
			return db.EnqueueNotificationTx(tx, notif)
		})
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// RunOverdueScanner 每 interval 调用 ScanOverdueOnce(时刻取 clock()); ctx 取消返回 nil。
func RunOverdueScanner(ctx context.Context, db *repo.DB, interval time.Duration, clock func() time.Time) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			now := clock()
			_, err := ScanOverdueOnce(ctx, db, now)
			if err != nil {
				// 记录错误但不中断循环
				_ = err
			}
		}
	}
}

// RunSessionCleaner 每 interval 清理过期会话; ctx 取消返回 nil。
func RunSessionCleaner(ctx context.Context, db *repo.DB, interval time.Duration, clock func() time.Time) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			now := clock()
			_, err := db.DeleteExpiredSessions(ctx, now)
			if err != nil {
				_ = err
			}
		}
	}
}
