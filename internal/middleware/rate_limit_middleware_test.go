package middleware

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLimitAuth(t *testing.T) {
	r := gin.New()
	auth := r.Group("/auth", LimitAuth())
	echo := func(c *gin.Context) { b, _ := io.ReadAll(c.Request.Body); c.String(200, string(b)) }
	auth.POST("/login", echo)
	auth.POST("/forget", echo)
	auth.GET("/me", echo)
	send := func(method, path, from, email string) (int, string) {
		req := httptest.NewRequest(method, path, strings.NewReader(`{"email":"`+email+`"}`))
		req.RemoteAddr = from + ":1000"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	times := func(n int, path, from, email string) (last int) {
		for i := 0; i < n; i++ {
			last, _ = send("POST", path, from, email)
		}
		return last
	}

	if code, body := send("POST", "/auth/login", "1.1.1.1", "a@x.id"); code != 200 || body != `{"email":"a@x.id"}` {
		t.Fatalf("first login: %d, handler got %q", code, body)
	}
	if got := times(9, "/auth/login", "1.1.1.1", "a@x.id"); got != 200 {
		t.Errorf("10th login: %d", got)
	}
	if got := times(1, "/auth/login", "1.1.1.1", " A@x.id"); got != 429 {
		t.Errorf("11th login: %d, want 429", got)
	}
	// The owner, elsewhere, is not locked out by someone guessing.
	if got := times(1, "/auth/login", "2.2.2.2", "a@x.id"); got != 200 {
		t.Errorf("login from another address: %d", got)
	}
	// One mailbox gets few emails, wherever the requests come from.
	times(3, "/auth/forget", "3.3.3.3", "a@x.id")
	if got := times(1, "/auth/forget", "4.4.4.4", "a@x.id"); got != 429 {
		t.Errorf("4th reset email: %d, want 429", got)
	}
	for i := 0; i < 100; i++ {
		if code, _ := send("GET", "/auth/me", "5.5.5.5", ""); code != 200 {
			t.Fatalf("GET is limited: %d", code)
		}
	}
	if got := times(61, "/auth/login", "6.6.6.6", ""); got != 429 {
		t.Errorf("61st request from one address: %d, want 429", got)
	}
}
