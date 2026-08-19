package domain

import "errors"

type ItemStatus string

const (
	ItemReceived ItemStatus = "received"
	ItemSorted   ItemStatus = "sorted"
	ItemWashing  ItemStatus = "washing"
	ItemIroning  ItemStatus = "ironing"
	ItemQC       ItemStatus = "qc"
	ItemShelved  ItemStatus = "shelved"
	ItemPicked   ItemStatus = "picked"
)

var (
	ErrInvalidTransition  = errors.New("invalid status transition")
	ErrReworkLimit        = errors.New("rework limit reached")
	ErrOrderNotCancelable = errors.New("order not cancelable")
	ErrNotFound           = errors.New("not found")
	ErrUnauthorized       = errors.New("unauthorized")
)

var transitions = map[ItemStatus][]ItemStatus{
	ItemReceived: {ItemSorted},
	ItemSorted:   {ItemWashing},
	ItemWashing:  {ItemIroning},
	ItemIroning:  {ItemQC},
	ItemQC:       {ItemShelved, ItemWashing},
	ItemShelved:  {ItemPicked},
	ItemPicked:   {},
}

// CanTransition 仅校验迁移表(spec §3.2, 共 7 条合法迁移), 不含返工次数判断。
func CanTransition(from, to ItemStatus) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// NextStatuses 返回 from 的全部合法目标状态, 无则返回空切片。
func NextStatuses(from ItemStatus) []ItemStatus {
	return transitions[from]
}
