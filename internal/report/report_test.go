package report_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/godaily/laundry-track/internal/pricing"
	"github.com/godaily/laundry-track/internal/report"
	"github.com/godaily/laundry-track/internal/service"
	"github.com/godaily/laundry-track/internal/testutil"
)

// AC-15: 2 完成单 + 1 取消单的日结数字与手算完全一致。
// 订单A: 2件无附加(2000×2)=4000, 无折扣, 10:00建 14:00取 → 4h。
// 订单B: 1件+去渍800=2800, 9折 → 2520, 10:00建 16:00取 → 6h。
// 订单C: 1件, 取消, 不计入。
// 期望: Orders=2 Items=3 Revenue=6520 ByCategory=[{衬衫,3,6800}] Avg=5.0。
func TestDayReport(t *testing.T) {
	e := testutil.NewEnv(t)
	ctx := context.Background()

	oa := e.CreateOrder(t, 2, false, pricing.Discount{Kind: "none"})
	ob, err := e.Svc.CreateOrder(ctx, service.CreateOrderReq{
		CustomerName:  "张三",
		CustomerPhone: "13712345678",
		StaffID:       e.B.Staff.ID,
		Discount:      pricing.Discount{Kind: "percent", Value: 9000},
		Items: []service.NewItemReq{{
			CategoryID: e.B.Category.ID, FabricID: e.B.Fabric.ID, AddonIDs: []int64{e.B.Addon.ID},
		}},
	})
	if err != nil {
		t.Fatalf("CreateOrder B: %v", err)
	}
	oc := e.CreateOrder(t, 1, false, pricing.Discount{Kind: "none"})
	if err := e.Svc.Cancel(ctx, oc.TicketNo, e.B.Staff.ID); err != nil {
		t.Fatalf("Cancel C: %v", err)
	}

	for _, o := range []string{oa.TicketNo, ob.TicketNo} {
		got, err := e.DB.GetOrderByTicket(ctx, o)
		if err != nil {
			t.Fatalf("get %s: %v", o, err)
		}
		for _, it := range got.Items {
			e.Advance(t, it.TagNo, testutil.PathToShelved...)
		}
	}
	e.Now = e.Now.Add(4 * time.Hour) // 14:00
	if err := e.Svc.Pickup(ctx, oa.TicketNo, e.B.Staff.ID); err != nil {
		t.Fatalf("Pickup A: %v", err)
	}
	e.Now = e.Now.Add(2 * time.Hour) // 16:00
	if err := e.Svc.Pickup(ctx, ob.TicketNo, e.B.Staff.ID); err != nil {
		t.Fatalf("Pickup B: %v", err)
	}

	r, err := report.Build(ctx, e.DB, "2026-08-18", time.UTC)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if r.Orders != 2 || r.Items != 3 {
		t.Errorf("orders=%d items=%d want 2/3", r.Orders, r.Items)
	}
	if r.RevenueCents != 6520 {
		t.Errorf("revenue=%d want 6520", r.RevenueCents)
	}
	if len(r.ByCategory) != 1 || r.ByCategory[0].Name != "衬衫" ||
		r.ByCategory[0].Items != 3 || r.ByCategory[0].RevenueCents != 6800 {
		t.Errorf("by_category=%+v want [{衬衫 3 6800}]", r.ByCategory)
	}
	if math.Abs(r.AvgTurnaroundHours-5.0) > 0.01 {
		t.Errorf("avg_turnaround=%f want 5.0", r.AvgTurnaroundHours)
	}
}
