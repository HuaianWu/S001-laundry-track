// Package pricing 计价纯函数(规则见 spec §5)。金额一律 int64 分。
package pricing

import (
	"errors"
	"math"
)

var ErrBadDiscount = errors.New("bad discount")

type ItemInput struct {
	BaseCents   int64
	FabricCoeff float64
	Urgent      bool    // ×1.5
	AddonCents  []int64 // 不参与系数, 直接累加
}

type Discount struct {
	Kind  string // none | percent | amount
	Value int64  // percent: 基点[1,10000]; amount: 分[0,subtotal]
}

// ItemPrice = round(BaseCents×FabricCoeff×(Urgent?1.5:1)) + ΣAddonCents, round=四舍五入到分。
func ItemPrice(in ItemInput) int64 {
	base := float64(in.BaseCents) * in.FabricCoeff
	if in.Urgent {
		base *= 1.5
	}
	price := int64(math.Round(base))
	for _, a := range in.AddonCents {
		price += a
	}
	return price
}

// OrderTotal 计算 subtotal 与折后 total; Kind/Value 越界返回 ErrBadDiscount。
// percent: total=round(subtotal×Value/10000); amount: total=subtotal−Value。
func OrderTotal(itemCents []int64, d Discount) (subtotal, total int64, err error) {
	for _, c := range itemCents {
		subtotal += c
	}
	switch d.Kind {
	case "none", "":
		total = subtotal
	case "percent":
		if d.Value < 1 || d.Value > 10000 {
			return 0, 0, ErrBadDiscount
		}
		total = int64(math.Round(float64(subtotal) * float64(d.Value) / 10000.0))
	case "amount":
		if d.Value < 0 || d.Value > subtotal {
			return 0, 0, ErrBadDiscount
		}
		total = subtotal - d.Value
	default:
		return 0, 0, ErrBadDiscount
	}
	return subtotal, total, nil
}
