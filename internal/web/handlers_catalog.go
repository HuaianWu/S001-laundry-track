package web

import (
	"net/http"
	"strconv"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/repo"
)

func requireOwner() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			staff := staffFromCtx(r.Context())
			if staff == nil || staff.Role != "owner" {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func handleCatalogGet(db *repo.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		cats, err := db.ListCategories(ctx, false)
		if err != nil {
			http.Error(w, "load categories", http.StatusInternalServerError)
			return
		}
		fabs, err := db.ListFabrics(ctx)
		if err != nil {
			http.Error(w, "load fabrics", http.StatusInternalServerError)
			return
		}
		addons, err := db.ListAddons(ctx, false)
		if err != nil {
			http.Error(w, "load addons", http.StatusInternalServerError)
			return
		}
		renderPage(w, "catalog.html", map[string]any{
			"Categories": cats,
			"Fabrics":    fabs,
			"Addons":     addons,
		})
	}
}

func handleCatalogPost(db *repo.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		ctx := r.Context()
		kind := r.FormValue("kind")
		idStr := r.FormValue("id")
		id, _ := strconv.ParseInt(idStr, 10, 64)

		switch kind {
		case "category":
			name := r.FormValue("name")
			priceStr := r.FormValue("base_price_cents")
			price, _ := strconv.ParseInt(priceStr, 10, 64)
			estStr := r.FormValue("est_hours")
			est, _ := strconv.Atoi(estStr)
			active := r.FormValue("active") == "1" || r.FormValue("active") == "true"
			c := &domain.Category{
				ID:             id,
				Name:           name,
				BasePriceCents: price,
				EstHours:       est,
				Active:         active,
			}
			if err := db.SaveCategory(ctx, c); err != nil {
				http.Error(w, "save category: "+err.Error(), http.StatusInternalServerError)
				return
			}
		case "fabric":
			name := r.FormValue("name")
			coeffStr := r.FormValue("coeff")
			var coeff float64
			if _, err := strconv.ParseFloat(coeffStr, 64); err != nil {
				coeff = 1.0
			} else {
				coeff, _ = strconv.ParseFloat(coeffStr, 64)
			}
			f := &domain.Fabric{ID: id, Name: name, Coeff: coeff}
			if err := db.SaveFabric(ctx, f); err != nil {
				http.Error(w, "save fabric: "+err.Error(), http.StatusInternalServerError)
				return
			}
		case "addon":
			name := r.FormValue("name")
			priceStr := r.FormValue("price_cents")
			price, _ := strconv.ParseInt(priceStr, 10, 64)
			active := r.FormValue("active") == "1" || r.FormValue("active") == "true"
			a := &domain.Addon{ID: id, Name: name, PriceCents: price, Active: active}
			if err := db.SaveAddon(ctx, a); err != nil {
				http.Error(w, "save addon: "+err.Error(), http.StatusInternalServerError)
				return
			}
		default:
			http.Error(w, "unknown kind", http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/catalog", http.StatusFound)
	}
}
