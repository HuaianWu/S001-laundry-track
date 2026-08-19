package web

import (
	"context"

	"github.com/godaily/laundry-track/internal/domain"
)

func staffFromCtx(ctx context.Context) *domain.Staff {
	v := ctx.Value(ctxKeyStaff)
	if v == nil {
		return nil
	}
	staff, ok := v.(*domain.Staff)
	if !ok {
		return nil
	}
	return staff
}
