package notify_test

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/notify"
	"github.com/godaily/laundry-track/internal/pricing"
	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/testutil"
)

type failProvider struct{}

func (failProvider) Send(context.Context, string, string) error {
	return context.DeadlineExceeded // 任意非 nil 错误
}

type slowProvider struct {
	delay   time.Duration
	started atomic.Int64
}

func (p *slowProvider) Send(ctx context.Context, phone, body string) error {
	p.started.Add(1)
	time.Sleep(p.delay)
	return nil
}

func enqueue(t *testing.T, db *repo.DB, orderID int64, due time.Time) {
	t.Helper()
	err := db.Tx(context.Background(), func(tx *sql.Tx) error {
		return db.EnqueueNotificationTx(tx, &domain.Notification{
			OrderID: orderID, Phone: "13712345678", Kind: "ready", Body: "测试",
			Status: "pending", NextRetryAt: due, CreatedAt: due,
		})
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
}

func one(t *testing.T, db *repo.DB, orderID int64) domain.Notification {
	t.Helper()
	ns, err := db.ListNotifications(context.Background(), orderID)
	if err != nil || len(ns) != 1 {
		t.Fatalf("ListNotifications: %v (n=%d)", err, len(ns))
	}
	return ns[0]
}

// AC-09: Provider 恒失败时退避间隔 1m/5m/25m(±5s), 第 4 次失败置 failed 终态。
func TestRetryBackoff(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 1, false, pricing.Discount{Kind: "none"})
	ctx := context.Background()
	base := time.Date(2026, 8, 18, 12, 0, 0, 0, time.UTC)
	enqueue(t, e.DB, o.ID, base)

	q := notify.NewQueue(e.DB, failProvider{}, 1)
	now := base
	q.Clock = func() time.Time { return now }

	intervals := []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Minute}
	for i, iv := range intervals {
		if _, err := q.ProcessDueOnce(ctx); err != nil {
			t.Fatalf("round %d: %v", i+1, err)
		}
		n := one(t, e.DB, o.ID)
		if n.Attempts != i+1 || n.Status != "pending" {
			t.Fatalf("round %d: attempts=%d status=%s", i+1, n.Attempts, n.Status)
		}
		want := now.Add(iv)
		if diff := n.NextRetryAt.Sub(want); diff < -5*time.Second || diff > 5*time.Second {
			t.Fatalf("round %d: next_retry_at=%v want ~%v", i+1, n.NextRetryAt, want)
		}
		now = n.NextRetryAt.Add(time.Second)
	}
	if _, err := q.ProcessDueOnce(ctx); err != nil {
		t.Fatalf("round 4: %v", err)
	}
	if n := one(t, e.DB, o.ID); n.Status != "failed" || n.Attempts != 4 {
		t.Fatalf("round 4: attempts=%d status=%s want 4/failed", n.Attempts, n.Status)
	}
}

// AC-10: 优雅停机 —— cancel 后 Run 返回, 已开始发送的条目全部落库为 sent, 不残留半途状态。
func TestGracefulDrain(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 1, false, pricing.Discount{Kind: "none"})
	due := time.Date(2026, 8, 18, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		enqueue(t, e.DB, o.ID, due)
	}

	slow := &slowProvider{delay: 50 * time.Millisecond}
	q := notify.NewQueue(e.DB, slow, 3)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return within 5s after cancel")
	}

	ns, err := e.DB.ListNotifications(context.Background(), o.ID)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	sent := 0
	for _, n := range ns {
		switch n.Status {
		case "sent":
			sent++
		case "pending":
			if n.Attempts != 0 {
				t.Errorf("notification %d: pending with attempts=%d (半途丢弃)", n.ID, n.Attempts)
			}
		default:
			t.Errorf("notification %d: unexpected status %s", n.ID, n.Status)
		}
	}
	if int64(sent) != slow.started.Load() {
		t.Errorf("sent=%d but provider started=%d (在途任务未 drain 完)", sent, slow.started.Load())
	}
}
