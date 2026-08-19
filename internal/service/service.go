package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"math/big"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/notify"
	"github.com/godaily/laundry-track/internal/pricing"
	"github.com/godaily/laundry-track/internal/repo"
)

type Service struct {
	db    *repo.DB
	queue *notify.Queue
	clock func() time.Time
}

func New(db *repo.DB, q *notify.Queue, clock func() time.Time) *Service {
	if clock == nil {
		clock = time.Now
	}
	return &Service{db: db, queue: q, clock: clock}
}

type NewItemReq struct {
	CategoryID int64
	FabricID   int64
	Color      string
	FlawNote   string
	AddonIDs   []int64
}

type CreateOrderReq struct {
	CustomerName  string
	CustomerPhone string
	StaffID       int64
	Urgent        bool // 整单加急: 基础价×1.5, 承诺时长减半
	Discount      pricing.Discount
	Items         []NewItemReq // 1..30 件
}

const ticketAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

func genTicket(now time.Time) string {
	b := make([]byte, 4)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(ticketAlphabet))))
		if err != nil {
			b[i] = ticketAlphabet[0]
			continue
		}
		b[i] = ticketAlphabet[n.Int64()]
	}
	return "L" + now.Format("060102") + string(b)
}

// CreateOrder UC-01: 单事务建单。ticket_no 格式 L+yymmdd+4位随机大写字母数字, 冲突重试 3 次;
// tag_no = ticket_no + "-" + 两位序号; promised_at = 建单时间 + max(各件品类 EstHours), urgent 减半。
func (s *Service) CreateOrder(ctx context.Context, r CreateOrderReq) (*domain.Order, error) {
	if len(r.Items) < 1 || len(r.Items) > 30 {
		return nil, fmt.Errorf("item count out of range: %d", len(r.Items))
	}
	now := s.clock()

	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		ticketNo := genTicket(now)
		o, err := s.tryCreateOrder(ctx, r, ticketNo, now)
		if err == nil {
			return o, nil
		}
		lastErr = err
		if !isTicketConflict(err) {
			return nil, err
		}
	}
	return nil, fmt.Errorf("create order: %w", lastErr)
}

func isTicketConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE") || strings.Contains(msg, "unique")
}

func (s *Service) tryCreateOrder(ctx context.Context, r CreateOrderReq, ticketNo string, now time.Time) (*domain.Order, error) {
	cats := make(map[int64]domain.Category, len(r.Items))
	fabs := make(map[int64]domain.Fabric, len(r.Items))
	addonSet := make(map[int64]struct{})
	for _, it := range r.Items {
		if _, ok := cats[it.CategoryID]; !ok {
			c, err := s.db.GetCategory(ctx, it.CategoryID)
			if err != nil {
				return nil, err
			}
			if !c.Active {
				return nil, fmt.Errorf("category %d inactive", c.ID)
			}
			cats[it.CategoryID] = *c
		}
		if _, ok := fabs[it.FabricID]; !ok {
			f, err := s.db.GetFabric(ctx, it.FabricID)
			if err != nil {
				return nil, err
			}
			fabs[it.FabricID] = *f
		}
		for _, aid := range it.AddonIDs {
			addonSet[aid] = struct{}{}
		}
	}
	var addonIDs []int64
	for id := range addonSet {
		addonIDs = append(addonIDs, id)
	}
	var addons []domain.Addon
	if len(addonIDs) > 0 {
		var err error
		addons, err = s.db.ListAddonsByIDs(ctx, addonIDs)
		if err != nil {
			return nil, err
		}
	}
	addonByID := make(map[int64]domain.Addon, len(addons))
	for _, a := range addons {
		addonByID[a.ID] = a
	}

	cust, err := s.db.UpsertCustomerByPhone(ctx, r.CustomerName, r.CustomerPhone)
	if err != nil {
		return nil, err
	}

	itemCents := make([]int64, 0, len(r.Items))
	maxEst := 0
	items := make([]domain.Item, 0, len(r.Items))
	for i, ir := range r.Items {
		c := cats[ir.CategoryID]
		f := fabs[ir.FabricID]
		if c.EstHours > maxEst {
			maxEst = c.EstHours
		}
		var addonCents []int64
		var itemAddons []domain.Addon
		for _, aid := range ir.AddonIDs {
			a := addonByID[aid]
			addonCents = append(addonCents, a.PriceCents)
			itemAddons = append(itemAddons, a)
		}
		pc := pricing.ItemPrice(pricing.ItemInput{
			BaseCents:   c.BasePriceCents,
			FabricCoeff: f.Coeff,
			Urgent:      r.Urgent,
			AddonCents:  addonCents,
		})
		itemCents = append(itemCents, pc)
		tag := fmt.Sprintf("%s-%02d", ticketNo, i+1)
		items = append(items, domain.Item{
			TagNo:      tag,
			CategoryID: c.ID,
			FabricID:   f.ID,
			Color:      ir.Color,
			FlawNote:   ir.FlawNote,
			PriceCents: pc,
			Status:     domain.ItemReceived,
			Addons:     itemAddons,
		})
	}

	subtotal, total, err := pricing.OrderTotal(itemCents, r.Discount)
	if err != nil {
		return nil, err
	}

	est := maxEst
	if r.Urgent {
		est = est / 2
	}
	promised := now.Add(time.Duration(est) * time.Hour)

	o := &domain.Order{
		TicketNo:      ticketNo,
		CustomerID:    cust.ID,
		StaffID:       r.StaffID,
		Urgent:        r.Urgent,
		Status:        domain.OrderOpen,
		DiscountKind:  r.Discount.Kind,
		DiscountValue: r.Discount.Value,
		SubtotalCents: subtotal,
		TotalCents:    total,
		PromisedAt:    promised,
		CreatedAt:     now,
		Items:         items,
	}

	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		return s.db.CreateOrderTx(tx, o)
	})
	if err != nil {
		return nil, err
	}

	for i := range o.Items {
		o.Items[i].OrderID = o.ID
	}
	return o, nil
}

// AdvanceItem UC-02/03: 校验迁移合法性后更新并写日志。qc→shelved 必须传 shelfCode;
// qc→washing 为返工(rework+1, 超 2 次返回 domain.ErrReworkLimit, note 必填)。
// 某件到 shelved 后若全单 shelved, 同事务入队 ready 通知(UC-04)。
func (s *Service) AdvanceItem(ctx context.Context, tagNo string, to domain.ItemStatus, staffID int64, note, shelfCode string) error {
	now := s.clock()

	it, err := s.db.GetItemByTag(ctx, tagNo)
	if err != nil {
		return err
	}
	from := it.Status
	if !domain.CanTransition(from, to) {
		return domain.ErrInvalidTransition
	}
	reworkDelta := 0
	if from == domain.ItemQC && to == domain.ItemWashing {
		if it.ReworkCount >= 2 {
			return domain.ErrReworkLimit
		}
		if note == "" {
			return domain.ErrInvalidTransition
		}
		reworkDelta = 1
	}
	if to == domain.ItemShelved && shelfCode == "" {
		return domain.ErrInvalidTransition
	}

	var ticket, custPhone string
	if to == domain.ItemShelved {
		ord, err := s.db.GetOrderByTicket(ctx, it.TagNo[:len(it.TagNo)-3])
		if err != nil {
			return err
		}
		ticket = ord.TicketNo
		cust, err := s.db.GetCustomer(ctx, ord.CustomerID)
		if err != nil {
			return err
		}
		custPhone = cust.Phone
	}

	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		if err := s.db.UpdateItemStatusTx(tx, it.ID, from, to, staffID, note, shelfCode, reworkDelta); err != nil {
			return err
		}
		if to == domain.ItemShelved {
			items, err := s.db.ListItemsByOrderTx(tx, it.OrderID)
			if err != nil {
				return err
			}
			allShelved := true
			for _, x := range items {
				if x.Status != domain.ItemShelved {
					allShelved = false
					break
				}
			}
			if allShelved {
				n := &domain.Notification{
					OrderID:     it.OrderID,
					Phone:       custPhone,
					Kind:        "ready",
					Body:        fmt.Sprintf("您的订单 %s 已全部完成, 请凭小票号到店取件", ticket),
					Status:      "pending",
					Attempts:    0,
					NextRetryAt: now,
					CreatedAt:   now,
				}
				if err := s.db.EnqueueNotificationTx(tx, n); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Pickup UC-05: 全部件 shelved 才可核销, 否则 domain.ErrInvalidTransition。
func (s *Service) Pickup(ctx context.Context, ticketNo string, staffID int64) error {
	now := s.clock()

	o, err := s.db.GetOrderByTicket(ctx, ticketNo)
	if err != nil {
		return err
	}
	if o.Status != domain.OrderOpen {
		return domain.ErrInvalidTransition
	}
	for _, it := range o.Items {
		if it.Status != domain.ItemShelved {
			return domain.ErrInvalidTransition
		}
	}

	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, it := range o.Items {
			if err := s.db.UpdateItemStatusTx(tx, it.ID, domain.ItemShelved, domain.ItemPicked, staffID, "picked", it.ShelfCode, 0); err != nil {
				return err
			}
		}
		return s.db.SetOrderCompletedTx(tx, o.ID, now)
	})
}

// Cancel UC-06: 所有件均处于 received/sorted 才可取消, 否则 domain.ErrOrderNotCancelable。
func (s *Service) Cancel(ctx context.Context, ticketNo string, staffID int64) error {
	now := s.clock()

	o, err := s.db.GetOrderByTicket(ctx, ticketNo)
	if err != nil {
		return err
	}
	if o.Status != domain.OrderOpen {
		return domain.ErrOrderNotCancelable
	}
	for _, it := range o.Items {
		if it.Status != domain.ItemReceived && it.Status != domain.ItemSorted {
			return domain.ErrOrderNotCancelable
		}
	}

	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		for _, it := range o.Items {
			if err := s.db.UpdateItemStatusTx(tx, it.ID, it.Status, domain.ItemPicked, staffID, "canceled", "", 0); err != nil {
				return err
			}
		}
		return s.db.SetOrderCanceledTx(tx, o.ID, now)
	})
}

// PublicQuery 顾客自查: 手机尾号 4 位不符返回 domain.ErrUnauthorized。
func (s *Service) PublicQuery(ctx context.Context, ticketNo, phoneSuffix4 string) (*domain.Order, error) {
	o, err := s.db.GetOrderByTicket(ctx, ticketNo)
	if err != nil {
		return nil, err
	}
	cust, err := s.db.GetCustomer(ctx, o.CustomerID)
	if err != nil {
		return nil, err
	}
	if len(cust.Phone) < 4 || cust.Phone[len(cust.Phone)-4:] != phoneSuffix4 {
		return nil, domain.ErrUnauthorized
	}
	return o, nil
}

// Login 校验 bcrypt 密码, 成功创建 12h 会话并返回 token; 失败返回 domain.ErrUnauthorized。
func (s *Service) Login(ctx context.Context, phone, password string) (string, error) {
	st, err := s.db.GetStaffByPhone(ctx, phone)
	if err != nil {
		return "", domain.ErrUnauthorized
	}
	if bcrypt.CompareHashAndPassword([]byte(st.PasswordHash), []byte(password)) != nil {
		return "", domain.ErrUnauthorized
	}
	now := s.clock()
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", err
	}
	tok := fmt.Sprintf("%x", token)
	sess := &domain.Session{
		Token:     tok,
		StaffID:   st.ID,
		ExpiresAt: now.Add(12 * time.Hour),
	}
	if err := s.db.CreateSession(ctx, sess); err != nil {
		return "", err
	}
	return tok, nil
}

// Auth token 无效或过期返回 domain.ErrUnauthorized。
func (s *Service) Auth(ctx context.Context, token string) (*domain.Staff, error) {
	sess, err := s.db.GetSession(ctx, token)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	if !s.clock().Before(sess.ExpiresAt) {
		return nil, domain.ErrUnauthorized
	}
	st, err := s.db.GetStaff(ctx, sess.StaffID)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	return st, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return s.db.DeleteSession(ctx, token)
}
