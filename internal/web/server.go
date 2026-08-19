// Package web chi 路由、会话 cookie 与 html/template 渲染(路由表见 spec §9)。
// 页面结构与样式遵循 specs/_shared/frontend-style.md。
package web

import (
	"embed"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/godaily/laundry-track/internal/repo"
	"github.com/godaily/laundry-track/internal/service"
)

//go:embed templates/* assets/*
var uiFS embed.FS

// NewServer 返回配置好路由的 *http.Server(srv.Handler 可直接用于 httptest)。
// 会话 cookie: lt_session(HttpOnly)。loc 为展示时区。
func NewServer(svc *service.Service, db *repo.DB, addr string, loc *time.Location) *http.Server {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestID)

	r.Get("/healthz", handleHealthz(db))

	r.Get("/login", handleLoginGet)
	r.Post("/login", handleLoginPost(svc))
	r.Post("/logout", handleLogout)

	r.Get("/q", handlePublicQueryGet)
	r.Post("/q", handlePublicQueryPost(svc))

	r.Group(func(r chi.Router) {
		r.Use(requireAuth(svc))
		r.Get("/", handleDashboard(svc, db, loc))
		r.Get("/orders", handleOrdersList(svc, db, loc))
		r.Get("/orders/new", handleNewOrderGet(svc, db))
		r.Post("/orders/new", handleNewOrderPost(svc))
		r.Get("/orders/{ticket}", handleOrderDetail(svc, db))
		r.Post("/items/{tag}/advance", handleAdvanceItem(svc))
		r.Post("/orders/{ticket}/pickup", handlePickup(svc))
		r.Post("/orders/{ticket}/cancel", handleCancel(svc))
		r.Get("/flow", handleFlow(db))
	})

	r.Group(func(r chi.Router) {
		r.Use(requireAuth(svc))
		r.Use(requireOwner())
		r.Get("/catalog", handleCatalogGet(db))
		r.Post("/catalog", handleCatalogPost(db))
		r.Get("/reports/daily", handleDailyReport(db, loc))
	})

	return &http.Server{
		Addr:    addr,
		Handler: r,
	}
}
