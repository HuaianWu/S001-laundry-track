package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/service"
)

func handleNewOrderGet(svc *service.Service, db *repo.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		cats, err := db.ListCategories(ctx, true)
		if err != nil {
			http.Error(w, "load categories", http.StatusInternalServerError)
			return
		}
		fabs, err := db.ListFabrics(ctx)
		if err != nil {
			http.Error(w, "load fabrics", http.StatusInternalServerError)
			return
		}
		addons, err := db.ListAddons(ctx, true)
		if err != nil {
			http.Error(w, "load addons", http.StatusInternalServerError)
			return
		}
		renderPage(w, "new_order.html", map[string]any{
			"Categories": cats,
			"Fabrics":    fabs,
			"Addons":     addons,
		})
	}
}

func handleNewOrderPost(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		staff := staffFromCtx(r.Context())
		if staff == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		req := service.CreateOrderReq{
			CustomerName:  r.FormValue("customer_name"),
			CustomerPhone: r.FormValue("customer_phone"),
			StaffID:       staff.ID,
			Urgent:        r.FormValue("urgent") == "1" || r.FormValue("urgent") == "true",
		}

		// discount
		dk := r.FormValue("discount_kind")
		if dk == "" {
			dk = "none"
		}
		dv := int64(0)
		if v := r.FormValue("discount_value"); v != "" {
			dv, _ = strconv.ParseInt(v, 10, 64)
		}
		req.Discount = discountFromForm(dk, dv)

		// items
		type itemReq struct {
			CategoryID int64
			FabricID   int64
			Color      string
			FlawNote   string
			AddonIDs   []int64
		}
		var items []itemReq
		for i := 1; ; i++ {
			prefix := "item_" + strconv.Itoa(i) + "_"
			catStr := r.FormValue(prefix + "category_id")
			if catStr == "" {
				break
			}
			catID, _ := strconv.ParseInt(catStr, 10, 64)
			fabID, _ := strconv.ParseInt(r.FormValue(prefix+"fabric_id"), 10, 64)
			color := r.FormValue(prefix + "color")
			flaw := r.FormValue(prefix + "flaw_note")
			var addonIDs []int64
			for j := 1; ; j++ {
				aStr := r.FormValue(prefix + "_addon_" + strconv.Itoa(j))
				if aStr == "" {
					break
				}
				aid, _ := strconv.ParseInt(aStr, 10, 64)
				addonIDs = append(addonIDs, aid)
			}
			items = append(items, itemReq{
				CategoryID: catID,
				FabricID:   fabID,
				Color:      color,
				FlawNote:   flaw,
				AddonIDs:   addonIDs,
			})
		}
		for _, it := range items {
			req.Items = append(req.Items, service.NewItemReq{
				CategoryID: it.CategoryID,
				FabricID:   it.FabricID,
				Color:      it.Color,
				FlawNote:   it.FlawNote,
				AddonIDs:   it.AddonIDs,
			})
		}

		o, err := svc.CreateOrder(r.Context(), req)
		if err != nil {
			http.Error(w, "create order failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/orders/"+o.TicketNo, http.StatusFound)
	}
}

func handleOrderDetail(svc *service.Service, db *repo.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ticket := chi.URLParam(r, "ticket")
		o, err := db.GetOrderByTicket(ctx, ticket)
		if err != nil {
			if err == domain.ErrNotFound {
				http.NotFound(w, r)
				return
			}
			http.Error(w, "load order", http.StatusInternalServerError)
			return
		}

		// 为每件衣物加载流转日志
		type itemWithLogs struct {
			Item domain.Item
			Logs []domain.StatusLog
		}
		var itemsWithLogs []itemWithLogs
		for _, it := range o.Items {
			logs, err := db.ListStatusLogs(ctx, it.ID)
			if err != nil {
				http.Error(w, "load logs", http.StatusInternalServerError)
				return
			}
			itemsWithLogs = append(itemsWithLogs, itemWithLogs{Item: it, Logs: logs})
		}

		renderPage(w, "order_detail.html", map[string]any{
			"Order": o,
			"Items": itemsWithLogs,
		})
	}
}

func handleAdvanceItem(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		tag := chi.URLParam(r, "tag")
		toStr := r.FormValue("to")
		note := r.FormValue("note")
		shelfCode := r.FormValue("shelf_code")

		to := domain.ItemStatus(toStr)
		staff := staffFromCtx(r.Context())
		if staff == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		err := svc.AdvanceItem(r.Context(), tag, to, staff.ID, note, shelfCode)
		if err != nil {
			http.Error(w, "advance failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/orders/"+strings.TrimSuffix(tag, "-"+tag[len(tag)-2:]), http.StatusFound)
	}
}

func handlePickup(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		ticket := chi.URLParam(r, "ticket")
		staff := staffFromCtx(r.Context())
		if staff == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		err := svc.Pickup(r.Context(), ticket, staff.ID)
		if err != nil {
			http.Error(w, "pickup failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/orders/"+ticket, http.StatusFound)
	}
}

func handleCancel(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		ticket := chi.URLParam(r, "ticket")
		staff := staffFromCtx(r.Context())
		if staff == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		err := svc.Cancel(r.Context(), ticket, staff.ID)
		if err != nil {
			http.Error(w, "cancel failed: "+err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/orders/"+ticket, http.StatusFound)
	}
}

func discountFromForm(kind string, value int64) (d struct {
	Kind  string
	Value int64
}) {
	d.Kind = kind
	d.Value = value
	return
}
