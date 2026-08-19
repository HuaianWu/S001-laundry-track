package pricing

import (
	"errors"
	"testing"
)

// AC-01
func TestItemPrice(t *testing.T) {
	cases := []struct {
		name string
		in   ItemInput
		want int64
	}{
		{"base_coeff_addon", ItemInput{BaseCents: 2000, FabricCoeff: 1.6, AddonCents: []int64{800}}, 4000},
		{"urgent", ItemInput{BaseCents: 1500, FabricCoeff: 0.9, Urgent: true}, 2025},
		{"rounding", ItemInput{BaseCents: 999, FabricCoeff: 1.3}, 1299},
	}
	for _, c := range cases {
		if got := ItemPrice(c.in); got != c.want {
			t.Errorf("%s: ItemPrice=%d want %d", c.name, got, c.want)
		}
	}
}

// AC-02
func TestOrderTotal(t *testing.T) {
	sub, total, err := OrderTotal([]int64{3000, 2000}, Discount{Kind: "percent", Value: 8800})
	if err != nil || sub != 5000 || total != 4400 {
		t.Errorf("percent: got (%d,%d,%v) want (5000,4400,nil)", sub, total, err)
	}
	if _, _, err := OrderTotal([]int64{3000, 2000}, Discount{Kind: "amount", Value: 6000}); !errors.Is(err, ErrBadDiscount) {
		t.Errorf("amount overflow: err=%v want ErrBadDiscount", err)
	}
	if _, _, err := OrderTotal([]int64{1000}, Discount{Kind: "percent", Value: 0}); !errors.Is(err, ErrBadDiscount) {
		t.Errorf("percent zero: err=%v want ErrBadDiscount", err)
	}
	if sub, total, err := OrderTotal([]int64{1000}, Discount{Kind: "none"}); err != nil || sub != 1000 || total != 1000 {
		t.Errorf("none: got (%d,%d,%v) want (1000,1000,nil)", sub, total, err)
	}
}
