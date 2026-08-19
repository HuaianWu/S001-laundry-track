package web

import (
	"net/http"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/repo"
)

func handleFlow(db *repo.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		statuses := []domain.ItemStatus{
			domain.ItemReceived,
			domain.ItemSorted,
			domain.ItemWashing,
			domain.ItemIroning,
			domain.ItemQC,
			domain.ItemShelved,
		}
		type column struct {
			Status domain.ItemStatus
			Items  []domain.Item
		}
		var columns []column
		for _, st := range statuses {
			items, err := db.ListItemsByStatus(ctx, st)
			if err != nil {
				http.Error(w, "load items", http.StatusInternalServerError)
				return
			}
			columns = append(columns, column{Status: st, Items: items})
		}
		renderPage(w, "flow.html", map[string]any{"Columns": columns})
	}
}
