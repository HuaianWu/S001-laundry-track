package service_test

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/pricing"
	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/service"
	"github.com/godaily/laundry-track/internal/testutil"
)

var none = pricing.Discount{Kind: "none"}

var ctx = context.Background()

// 建单基线: 计价快照/票号格式/承诺时间/标签号/初始状态。
func TestCreateOrderBasics(t *testing.T) {
	e := testutil.NewEnv(t)
	o, err := e.Svc.CreateOrder(ctx, service.CreateOrderReq{
		CustomerName:  "张三",
		CustomerPhone: "13712345678",
		StaffID:       e.B.Staff.ID,
		Discount:      none,
		Items: []service.NewItemReq{{
			CategoryID: e.B.Category.ID, FabricID: e.B.Fabric.ID,
			Color: "白", AddonIDs: []int64{e.B.Addon.ID},
		}},
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if !regexp.MustCompile(`^L\d{6}[A-Z0-9]{4}$`).MatchString(o.TicketNo) {
		t.Errorf("ticket_no=%q 格式不符", o.TicketNo)
	}
	if o.SubtotalCents != 2800 || o.TotalCents != 2800 {
		t.Errorf("subtotal=%d total=%d want 2800/2800", o.SubtotalCents, o.TotalCents)
	}
	if want := e.Now.Add(48 * time.Hour); !o.PromisedAt.Equal(want) {
		t.Errorf("promised_at=%v want %v", o.PromisedAt, want)
	}
	if len(o.Items) != 1 {
		t.Fatalf("items=%d want 1", len(o.Items))
	}
	if o.Items[0].TagNo != o.TicketNo+"-01" {
		t.Errorf("tag_no=%q want %q", o.Items[0].TagNo, o.TicketNo+"-01")
	}
	if o.Items[0].Status != domain.ItemReceived || o.Items[0].PriceCents != 2800 {
		t.Errorf("item status=%s price=%d want received/2800", o.Items[0].Status, o.Items[0].PriceCents)
	}
}

// AC-04: 跳级迁移被拒且无副作用。
func TestAdvanceIllegalJump(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 1, false, none)
	tag := o.Items[0].TagNo
	if err := e.Svc.AdvanceItem(ctx, tag, domain.ItemWashing, e.B.Staff.ID, "", ""); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("err=%v want ErrInvalidTransition", err)
	}
	logs, err := e.DB.ListStatusLogs(ctx, o.Items[0].ID)
	if err != nil {
		t.Fatalf("ListStatusLogs: %v", err)
	}
	if len(logs) != 1 {
		t.Errorf("logs=%d want 1(仅建单日志, 非法迁移不得写库)", len(logs))
	}
	it, err := e.DB.GetItemByTag(ctx, tag)
	if err != nil || it.Status != domain.ItemReceived {
		t.Errorf("status=%v err=%v want received/nil", it, err)
	}
}

// AC-05: 返工两次后第三次 qc→washing 返回 ErrReworkLimit。
func TestReworkLimit(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 1, false, none)
	tag := o.Items[0].TagNo
	e.Advance(t, tag, domain.ItemSorted, domain.ItemWashing, domain.ItemIroning, domain.ItemQC)
	for i := 0; i < 2; i++ {
		e.Advance(t, tag, domain.ItemWashing, domain.ItemIroning, domain.ItemQC)
	}
	if err := e.Svc.AdvanceItem(ctx, tag, domain.ItemWashing, e.B.Staff.ID, "third", ""); !errors.Is(err, domain.ErrReworkLimit) {
		t.Fatalf("err=%v want ErrReworkLimit", err)
	}
}

// AC-06: 全件上架才产生恰一条 ready 通知。
func TestReadyNotification(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 2, false, none)
	e.Advance(t, o.Items[0].TagNo, testutil.PathToShelved...)
	ns, err := e.DB.ListNotifications(ctx, o.ID)
	if err != nil {
		t.Fatalf("ListNotifications: %v", err)
	}
	if len(ns) != 0 {
		t.Fatalf("首件上架即产生通知: %d", len(ns))
	}
	e.Advance(t, o.Items[1].TagNo, testutil.PathToShelved...)
	ns, _ = e.DB.ListNotifications(ctx, o.ID)
	if len(ns) != 1 || ns[0].Kind != "ready" || ns[0].Status != "pending" {
		t.Fatalf("want 恰 1 条 pending ready, got %+v", ns)
	}
}

// AC-07: 存在非 shelved 件时拒绝核销; 全 shelved 核销后订单 completed。
func TestPickup(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 2, false, none)
	e.Advance(t, o.Items[0].TagNo, testutil.PathToShelved...)
	if err := e.Svc.Pickup(ctx, o.TicketNo, e.B.Staff.ID); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("err=%v want ErrInvalidTransition", err)
	}
	e.Advance(t, o.Items[1].TagNo, testutil.PathToShelved...)
	e.Now = e.Now.Add(4 * time.Hour)
	if err := e.Svc.Pickup(ctx, o.TicketNo, e.B.Staff.ID); err != nil {
		t.Fatalf("Pickup: %v", err)
	}
	got, err := e.DB.GetOrderByTicket(ctx, o.TicketNo)
	if err != nil {
		t.Fatalf("GetOrderByTicket: %v", err)
	}
	if got.Status != domain.OrderCompleted || got.PickedAt.IsZero() {
		t.Errorf("status=%s picked_at=%v want completed/非零", got.Status, got.PickedAt)
	}
	for _, it := range got.Items {
		if it.Status != domain.ItemPicked {
			t.Errorf("item %s status=%s want picked", it.TagNo, it.Status)
		}
	}
}

// AC-08: 任一件已开洗则不可取消; 全 received 可取消。
func TestCancel(t *testing.T) {
	e := testutil.NewEnv(t)
	o1 := e.CreateOrder(t, 2, false, none)
	e.Advance(t, o1.Items[0].TagNo, domain.ItemSorted, domain.ItemWashing)
	if err := e.Svc.Cancel(ctx, o1.TicketNo, e.B.Staff.ID); !errors.Is(err, domain.ErrOrderNotCancelable) {
		t.Fatalf("err=%v want ErrOrderNotCancelable", err)
	}
	o2 := e.CreateOrder(t, 2, false, none)
	if err := e.Svc.Cancel(ctx, o2.TicketNo, e.B.Staff.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	got, _ := e.DB.GetOrderByTicket(ctx, o2.TicketNo)
	if got.Status != domain.OrderCanceled || got.CanceledAt.IsZero() {
		t.Errorf("status=%s canceled_at=%v want canceled/非零", got.Status, got.CanceledAt)
	}
}

// AC-12: 尾号不符 ErrUnauthorized; 相符返回订单。
func TestPublicQuery(t *testing.T) {
	e := testutil.NewEnv(t)
	o := e.CreateOrder(t, 1, false, none)
	if _, err := e.Svc.PublicQuery(ctx, o.TicketNo, "0000"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("err=%v want ErrUnauthorized", err)
	}
	got, err := e.Svc.PublicQuery(ctx, o.TicketNo, "5678")
	if err != nil || got.TicketNo != o.TicketNo {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

// AC-14: 第二件品类不存在 → 整单回滚零残留。
func TestCreateOrderRollback(t *testing.T) {
	e := testutil.NewEnv(t)
	_, err := e.Svc.CreateOrder(ctx, service.CreateOrderReq{
		CustomerName:  "李四",
		CustomerPhone: "13800001111",
		StaffID:       e.B.Staff.ID,
		Discount:      none,
		Items: []service.NewItemReq{
			{CategoryID: e.B.Category.ID, FabricID: e.B.Fabric.ID},
			{CategoryID: 99999, FabricID: e.B.Fabric.ID},
		},
	})
	if err == nil {
		t.Fatal("want error, got nil")
	}
	_, total, err := e.DB.ListOrders(ctx, repo.OrderFilter{Page: 1, PerPage: 10})
	if err != nil {
		t.Fatalf("ListOrders: %v", err)
	}
	if total != 0 {
		t.Errorf("orders=%d want 0(整单回滚)", total)
	}
}

// 会话: 错误密码拒绝; 正确密码发 12h 会话; 过期后 Auth 失败。
func TestLoginAuth(t *testing.T) {
	e := testutil.NewEnv(t)
	if _, err := e.Svc.Login(ctx, e.B.Staff.Phone, "wrong"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("wrong password: err=%v want ErrUnauthorized", err)
	}
	tok, err := e.Svc.Login(ctx, e.B.Staff.Phone, testutil.AdminPassword)
	if err != nil || tok == "" {
		t.Fatalf("Login: %v", err)
	}
	st, err := e.Svc.Auth(ctx, tok)
	if err != nil || st.ID != e.B.Staff.ID {
		t.Fatalf("Auth: %v", err)
	}
	e.Now = e.Now.Add(13 * time.Hour)
	if _, err := e.Svc.Auth(ctx, tok); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired: err=%v want ErrUnauthorized", err)
	}
}
