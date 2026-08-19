package web

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/godaily/laundry-track/internal/domain"
	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/service"
)

const sessionCookieName = "lt_session"

func handleHealthz(db *repo.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.Conn().PingContext(ctx); err != nil {
			http.Error(w, `{"status":"error"}`, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"status":"ok"}`)
	}
}

func handleLoginGet(w http.ResponseWriter, r *http.Request) {
	renderPage(w, "login.html", map[string]any{})
}

func handleLoginPost(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		phone := r.FormValue("phone")
		password := r.FormValue("password")
		token, err := svc.Login(r.Context(), phone, password)
		if err != nil {
			if errors.Is(err, domain.ErrUnauthorized) {
				http.Redirect(w, r, "/login?err=1", http.StatusFound)
				return
			}
			http.Error(w, "login failed", http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			MaxAge:   int(12 * time.Hour / time.Second),
		})
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	http.Redirect(w, r, "/login", http.StatusFound)
}

func requireAuth(svc *service.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ""
			if c, err := r.Cookie(sessionCookieName); err == nil {
				token = c.Value
			}
			if token == "" {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			staff, err := svc.Auth(r.Context(), token)
			if err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			ctx := context.WithValue(r.Context(), ctxKeyStaff, staff)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type ctxKey string

const ctxKeyStaff ctxKey = "staff"

func handlePublicQueryGet(w http.ResponseWriter, r *http.Request) {
	renderPage(w, "q.html", map[string]any{})
}

func handlePublicQueryPost(svc *service.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		ticket := r.FormValue("ticket")
		suffix := r.FormValue("phone")
		if ticket == "" || suffix == "" {
			http.Redirect(w, r, "/q?err=1", http.StatusFound)
			return
		}
		o, err := svc.PublicQuery(r.Context(), ticket, suffix)
		if err != nil {
			if errors.Is(err, domain.ErrUnauthorized) || errors.Is(err, domain.ErrNotFound) {
				http.Redirect(w, r, "/q?err=1", http.StatusFound)
				return
			}
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}
		renderPage(w, "q_result.html", map[string]any{"Order": o})
	}
}

func handleDashboard(svc *service.Service, db *repo.DB, loc *time.Location) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		now := time.Now().In(loc)
		today := now.Format("2006-01-02")
		agg, err := db.AggregateDay(ctx, today, loc)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "dashboard error", http.StatusInternalServerError)
			return
		}

		statusCounts, err := db.CountItemsByStatus(ctx)
		if err != nil {
			http.Error(w, "dashboard error", http.StatusInternalServerError)
			return
		}

		orders, _, err := db.ListOrders(ctx, repo.OrderFilter{Page: 1, PerPage: 20})
		if err != nil {
			http.Error(w, "dashboard error", http.StatusInternalServerError)
			return
		}

		renderPage(w, "dashboard.html", map[string]any{
			"OrdersToday":  agg.Orders,
			"ItemsToday":   agg.Items,
			"StatusCounts": statusCounts,
			"RecentOrders": orders,
		})
	}
}

func handleOrdersList(svc *service.Service, db *repo.DB, loc *time.Location) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		status := r.URL.Query().Get("status")
		kw := r.URL.Query().Get("kw")
		page := 1
		if p := r.URL.Query().Get("page"); p != "" {
			fmt.Sscanf(p, "%d", &page)
		}
		if page < 1 {
			page = 1
		}
		perPage := 20
		orders, total, err := db.ListOrders(ctx, repo.OrderFilter{
			Status:  status,
			Kw:      kw,
			Page:    page,
			PerPage: perPage,
		})
		if err != nil {
			http.Error(w, "list orders error", http.StatusInternalServerError)
			return
		}
		pages := (total + perPage - 1) / perPage
		if pages < 1 {
			pages = 1
		}
		renderPage(w, "orders.html", map[string]any{
			"Orders": orders,
			"Total":  total,
			"Page":   page,
			"Pages":  pages,
			"Status": status,
			"Kw":     kw,
		})
	}
}

func renderPage(w http.ResponseWriter, name string, data map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
}

var _ = url.Values{}
var _ = strings.TrimSpace
var _ = chi.URLParam
