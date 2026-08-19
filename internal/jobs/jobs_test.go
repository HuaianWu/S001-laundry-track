package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/godaily/laundry-track/internal/jobs"
	"github.com/godaily/laundry-track/internal/pricing"
	"github.com/godaily/laundry-track/internal/testutil"
)

// AC-11: 首扫入队 1 条; 10min 内不重复; 间隔 48h 才有下一条; 每单上限 3 条。
func TestOverdueScan(t *testing.T) {
	e := testutil.NewEnv(t)
	ctx := context.Background()
	o := e.CreateOrder(t, 1, false, pricing.Discount{Kind: "none"})
	e.Advance(t, o.Items[0].TagNo, testutil.PathToShelved...)

	promised := e.Now.Add(48 * time.Hour)
	scan := func(at time.Time) int {
		t.Helper()
		n, err := jobs.ScanOverdueOnce(ctx, e.DB, at)
		if err != nil {
			t.Fatalf("ScanOverdueOnce(%v): %v", at, err)
		}
		return n
	}

	if n := scan(promised.Add(71 * time.Hour)); n != 0 {
		t.Fatalf("未到 72h 即入队 %d 条", n)
	}
	t1 := promised.Add(73 * time.Hour)
	if n := scan(t1); n != 1 {
		t.Fatalf("首扫=%d want 1", n)
	}
	if n := scan(t1.Add(10 * time.Minute)); n != 0 {
		t.Fatalf("10min 重复入队 %d 条", n)
	}
	t2 := t1.Add(49 * time.Hour)
	if n := scan(t2); n != 1 {
		t.Fatalf("第二条=%d want 1", n)
	}
	t3 := t2.Add(49 * time.Hour)
	if n := scan(t3); n != 1 {
		t.Fatalf("第三条=%d want 1", n)
	}
	if n := scan(t3.Add(49 * time.Hour)); n != 0 {
		t.Fatalf("超过 3 条上限仍入队 %d 条", n)
	}

	ns, err := e.DB.ListNotifications(ctx, o.ID)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	overdue := 0
	for _, n := range ns {
		if n.Kind == "overdue" {
			overdue++
		}
	}
	if overdue != 3 {
		t.Errorf("overdue 通知=%d want 3", overdue)
	}
}
