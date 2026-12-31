package config

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestServerLogAndClientAddress(t *testing.T) {
	var log bytes.Buffer
	old := gin.DefaultWriter
	gin.DefaultWriter = &log
	t.Cleanup(func() { gin.DefaultWriter = old })

	r := newEngine()
	var seen string
	r.GET("/verify", func(c *gin.Context) { seen = c.ClientIP() })
	from := func(remote string) string {
		req := httptest.NewRequest("GET", "/verify?token=secret", nil)
		req.RemoteAddr = remote + ":1"
		req.Header.Set("X-Forwarded-For", "9.9.9.9")
		r.ServeHTTP(httptest.NewRecorder(), req)
		return seen
	}
	if got := from("172.18.0.5"); got != "9.9.9.9" {
		t.Errorf("behind the proxy: %s", got)
	}
	if got := from("8.8.8.8"); got != "8.8.8.8" {
		t.Errorf("a stranger chose its own address: %s", got)
	}
	if !strings.Contains(log.String(), "GET /verify\n") || strings.Contains(log.String(), "secret") {
		t.Errorf("log: %s", log.String())
	}
}
