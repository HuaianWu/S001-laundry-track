// Package notify 通知队列: mock 短信通道 + 指数退避重试(1m/5m/25m, 第 4 次失败置 failed)。
package notify

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/repo"
)

type Provider interface {
	Send(ctx context.Context, phone, body string) error
}

// MockSMS 打印日志并固定成功的 Provider。
type MockSMS struct{}

// NewMockSMS 返回打印日志并固定成功的 Provider。
func NewMockSMS() Provider {
	return &MockSMS{}
}

func (m *MockSMS) Send(ctx context.Context, phone, body string) error {
	log.Printf("[notify] mock sms to %s: %s", phone, body)
	return nil
}

type Queue struct {
	// Clock 供测试注入; NewQueue 默认 time.Now。
	Clock func() time.Time

	// 以下内部字段实现时可自由调整。
	db       *repo.DB
	provider Provider
	workers  int
}

// NewQueue workers 建议 3; 内部有界通道容量 64。
func NewQueue(db *repo.DB, p Provider, workers int) *Queue {
	if workers <= 0 {
		workers = 3
	}
	return &Queue{
		Clock:    time.Now,
		db:       db,
		provider: p,
		workers:  workers,
	}
}

// ProcessDueOnce 同步执行一轮 claim(limit=50)+发送(worker 并发), 返回处理条数。
// 退避规则: 第 n 次失败(n=1,2,3)置 next_retry_at=Clock()+{1m,5m,25m}[n-1]; 第 4 次失败置 failed。
func (q *Queue) ProcessDueOnce(ctx context.Context) (int, error) {
	now := q.Clock()
	items, err := q.db.ClaimDueNotifications(ctx, now, 50)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}

	jobs := make(chan int, len(items))
	var wg sync.WaitGroup
	for i := 0; i < q.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				q.processOne(items[idx])
			}
		}()
	}
	for i := range items {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return len(items), nil
}

func (q *Queue) processOne(n domain.Notification) {
	// 发送与结果写库禁止使用外层可取消 ctx, 否则 cancel 后写库失败导致 sent<started。
	ctx := context.Background()
	if err := q.provider.Send(ctx, n.Phone, n.Body); err != nil {
		attempts := n.Attempts + 1
		if attempts >= 4 {
			_ = q.db.MarkNotificationFailed(ctx, n.ID, attempts, err.Error(), q.Clock(), true)
			return
		}
		backoff := []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Minute}
		next := q.Clock().Add(backoff[attempts-1])
		_ = q.db.MarkNotificationFailed(ctx, n.ID, attempts, err.Error(), next, false)
		return
	}
	_ = q.db.MarkNotificationSent(ctx, n.ID, q.Clock())
}

// Run 阻塞运行: 启动后立即执行一轮 ProcessDueOnce, 之后每 5s 一轮; ctx 取消后等待在途任务完成再返回 nil。
func (q *Queue) Run(ctx context.Context) error {
	_, _ = q.ProcessDueOnce(ctx)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_, _ = q.ProcessDueOnce(ctx)
		}
	}
}
