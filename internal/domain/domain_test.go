package domain

import "testing"

// AC-03: 7 状态 × 7 目标穷举, 仅 7 条合法(含 qc→washing 返工)。
func TestCanTransitionExhaustive(t *testing.T) {
	all := []ItemStatus{ItemReceived, ItemSorted, ItemWashing, ItemIroning, ItemQC, ItemShelved, ItemPicked}
	legal := map[[2]ItemStatus]bool{
		{ItemReceived, ItemSorted}: true,
		{ItemSorted, ItemWashing}:  true,
		{ItemWashing, ItemIroning}: true,
		{ItemIroning, ItemQC}:      true,
		{ItemQC, ItemShelved}:      true,
		{ItemQC, ItemWashing}:      true, // 返工
		{ItemShelved, ItemPicked}:  true,
	}
	for _, from := range all {
		for _, to := range all {
			if got, want := CanTransition(from, to), legal[[2]ItemStatus{from, to}]; got != want {
				t.Errorf("CanTransition(%s,%s)=%v want %v", from, to, got, want)
			}
		}
	}
}

func TestNextStatuses(t *testing.T) {
	if got := NextStatuses(ItemQC); len(got) != 2 {
		t.Errorf("NextStatuses(qc)=%v want 2 targets", got)
	}
	if got := NextStatuses(ItemPicked); len(got) != 0 {
		t.Errorf("NextStatuses(picked)=%v want empty", got)
	}
}
