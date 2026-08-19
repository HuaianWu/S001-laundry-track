// Package testutil 测试基建(完整实现, 非桩): 临时库、种子数据与标准测试环境。
package testutil

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/notify"
	"github.com/godaily/laundry-track/internal/pricing"
	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/service"
)

// AdminPassword 种子 owner 的明文密码。
const AdminPassword = "admin123"

// PathToShelved received 之后到上架的完整推进路径。
var PathToShelved = []domain.ItemStatus{
	domain.ItemSorted, domain.ItemWashing, domain.ItemIroning, domain.ItemQC, domain.ItemShelved,
}

type Basics struct {
	Staff    domain.Staff    // owner, phone 13800000000
	Category domain.Category // 衬衫 base 2000 est 48h
	Fabric   domain.Fabric   // 棉麻 coeff 1.0
	Addon    domain.Addon    // 去渍 800
}

// NewDB 在临时目录建库, 测试结束自动关闭。
func NewDB(t *testing.T) *repo.DB {
	t.Helper()
	db, err := repo.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("repo.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// SeedBasics 写入 1 店员/1 品类/1 面料/1 附加服务。
func SeedBasics(t *testing.T, db *repo.DB) Basics {
	t.Helper()
	ctx := context.Background()
	hash, err := bcrypt.GenerateFromPassword([]byte(AdminPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	b := Basics{
		Staff:    domain.Staff{Name: "老板", Phone: "13800000000", PasswordHash: string(hash), Role: "owner"},
		Category: domain.Category{Name: "衬衫", BasePriceCents: 2000, EstHours: 48, Active: true},
		Fabric:   domain.Fabric{Name: "棉麻", Coeff: 1.0},
		Addon:    domain.Addon{Name: "去渍", PriceCents: 800, Active: true},
	}
	if err := db.CreateStaff(ctx, &b.Staff); err != nil {
		t.Fatalf("CreateStaff: %v", err)
	}
	if err := db.SaveCategory(ctx, &b.Category); err != nil {
		t.Fatalf("SaveCategory: %v", err)
	}
	if err := db.SaveFabric(ctx, &b.Fabric); err != nil {
		t.Fatalf("SaveFabric: %v", err)
	}
	if err := db.SaveAddon(ctx, &b.Addon); err != nil {
		t.Fatalf("SaveAddon: %v", err)
	}
	return b
}

// Env 标准测试环境: 种子库 + 可拨动时钟的 Service。
// 修改 Now 字段即可推进 Service 视角的当前时间。
type Env struct {
	DB  *repo.DB
	Svc *service.Service
	B   Basics
	Now time.Time
}

func NewEnv(t *testing.T) *Env {
	t.Helper()
	e := &Env{Now: time.Date(2026, 8, 18, 10, 0, 0, 0, time.UTC)}
	e.DB = NewDB(t)
	e.B = SeedBasics(t, e.DB)
	q := notify.NewQueue(e.DB, notify.NewMockSMS(), 1)
	e.Svc = service.New(e.DB, q, func() time.Time { return e.Now })
	return e
}

// CreateOrder 建 items 件同品类同面料无附加服务的订单(顾客 张三/13712345678)。
func (e *Env) CreateOrder(t *testing.T, items int, urgent bool, d pricing.Discount) *domain.Order {
	t.Helper()
	reqItems := make([]service.NewItemReq, items)
	for i := range reqItems {
		reqItems[i] = service.NewItemReq{CategoryID: e.B.Category.ID, FabricID: e.B.Fabric.ID, Color: "白"}
	}
	o, err := e.Svc.CreateOrder(context.Background(), service.CreateOrderReq{
		CustomerName:  "张三",
		CustomerPhone: "13712345678",
		StaffID:       e.B.Staff.ID,
		Urgent:        urgent,
		Discount:      d,
		Items:         reqItems,
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	return o
}

// Advance 依次推进衣物状态; 目标为 shelved 时自动带货位 A-01。
func (e *Env) Advance(t *testing.T, tagNo string, path ...domain.ItemStatus) {
	t.Helper()
	for _, st := range path {
		shelf := ""
		if st == domain.ItemShelved {
			shelf = "A-01"
		}
		if err := e.Svc.AdvanceItem(context.Background(), tagNo, st, e.B.Staff.ID, "t", shelf); err != nil {
			t.Fatalf("AdvanceItem %s→%s: %v", tagNo, st, err)
		}
	}
}
