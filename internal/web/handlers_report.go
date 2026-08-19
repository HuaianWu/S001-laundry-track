package web

import (
	"net/http"
	"time"

	"github.com/godaily/laundry-track/internal/report"
	"github.com/godaily/laundry-track/internal/repo"
)

func handleDailyReport(db *repo.DB, loc *time.Location) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		day := r.URL.Query().Get("day")
		if day == "" {
			day = time.Now().In(loc).Format("2006-01-02")
		}
		rep, err := report.Build(ctx, db, day, loc)
		if err != nil {
			http.Error(w, "build report: "+err.Error(), http.StatusInternalServerError)
			return
		}
		renderPage(w, "daily_report.html", map[string]any{"Report": rep})
	}
}
