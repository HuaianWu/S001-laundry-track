package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/godaily/laundry-track/internal/testutil"
	"github.com/godaily/laundry-track/internal/web"
)

// AC-16: /healthz 无鉴权 200; 未登录访问 /orders 302 至 /login; 登录后 200。
func TestAuthRouting(t *testing.T) {
	e := testutil.NewEnv(t)
	srv := web.NewServer(e.Svc, e.DB, ":0", time.UTC)
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}

	resp, err := client.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("healthz=%d want 200", resp.StatusCode)
	}

	resp, err = client.Get(ts.URL + "/orders")
	if err != nil {
		t.Fatalf("orders: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(resp.Header.Get("Location"), "/login") {
		t.Errorf("未登录 /orders: code=%d loc=%q want 302 /login", resp.StatusCode, resp.Header.Get("Location"))
	}

	resp, err = client.PostForm(ts.URL+"/login", url.Values{
		"phone":    {e.B.Staff.Phone},
		"password": {testutil.AdminPassword},
	})
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	resp.Body.Close()
	var cookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "lt_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("login 未返回 lt_session cookie (code=%d)", resp.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/orders", nil)
	req.AddCookie(cookie)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("orders with cookie: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("登录后 /orders=%d want 200", resp.StatusCode)
	}
}
