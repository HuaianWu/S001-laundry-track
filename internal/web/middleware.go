package web

import (
	"net/http"

	"github.com/godaily/laundry-track/internal/service"
)

func authMiddleware(svc *service.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie("lt_session")
			if err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			staff, err := svc.Auth(r.Context(), cookie.Value)
			if err != nil {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			_ = staff
			next.ServeHTTP(w, r)
		})
	}
}
