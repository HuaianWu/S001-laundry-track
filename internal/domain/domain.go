// Package domain 领域实体、状态机与哨兵错误。字段与表结构一一对应(spec §3.1)。
package domain

import "time"

const (
	OrderOpen      = "open"
	OrderCompleted = "completed"
	OrderCanceled  = "canceled"
)

type Staff struct {
	ID           int64
	Name         string
	Phone        string
	PasswordHash string
	Role         string // owner | clerk
	CreatedAt    time.Time
}

type Customer struct {
	ID        int64
	Name      string
	Phone     string
	Note      string
	CreatedAt time.Time
}

type Category struct {
	ID             int64
	Name           string
	BasePriceCents int64
	EstHours       int
	Active         bool
}

type Fabric struct {
	ID    int64
	Name  string
	Coeff float64
}

type Addon struct {
	ID         int64
	Name       string
	PriceCents int64
	Active     bool
}

type Order struct {
	ID            int64
	TicketNo      string
	CustomerID    int64
	StaffID       int64
	Urgent        bool
	Status        string // open | completed | canceled
	DiscountKind  string // none | percent | amount
	DiscountValue int64
	SubtotalCents int64
	TotalCents    int64
	PromisedAt    time.Time
	PickedAt      time.Time // 零值=未取件
	CanceledAt    time.Time // 零值=未取消
	CreatedAt     time.Time
	Items         []Item
}

type Item struct {
	ID          int64
	OrderID     int64
	TagNo       string
	CategoryID  int64
	FabricID    int64
	Color       string
	FlawNote    string
	PriceCents  int64
	Status      ItemStatus
	ShelfCode   string
	ReworkCount int
	Addons      []Addon
}

type StatusLog struct {
	ID         int64
	ItemID     int64
	FromStatus ItemStatus // 首条日志(建单)为空串
	ToStatus   ItemStatus
	StaffID    int64
	Note       string
	CreatedAt  time.Time
}

type Notification struct {
	ID          int64
	OrderID     int64
	Phone       string
	Kind        string // ready | overdue
	Body        string
	Status      string // pending | sent | failed
	Attempts    int
	NextRetryAt time.Time
	LastError   string
	CreatedAt   time.Time
	SentAt      time.Time // 零值=未发送
}

type Session struct {
	Token     string
	StaffID   int64
	ExpiresAt time.Time
}
