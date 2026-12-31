package monitor

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
	"github.com/gin-gonic/gin"
)

func TestServerErrorsAreReportedWithoutPersonalData(t *testing.T) {
	sent := &sentry.MockTransport{}
	o := options("https://key@example.com/1")
	o.Transport = sent
	if err := sentry.Init(o); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sentry.CurrentHub().BindClient(nil) })

	r := gin.New()
	r.Use(Requests())
	r.GET("/users/:id", func(c *gin.Context) {
		_ = c.Error(errors.New("no answer for budi@example.com, 081234567890"))
		c.Status(500)
	})
	r.GET("/fine", func(c *gin.Context) { c.Status(404) })
	for _, path := range []string{"/fine", "/users/123?token=secret"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer secret")
		r.ServeHTTP(httptest.NewRecorder(), req)
	}

	events := sent.Events()
	if len(events) != 1 {
		t.Fatalf("%d events, want 1", len(events))
	}
	e := events[0]
	raw, err := e.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"budi@", "081234567890", "secret", "users/123"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("report contains %q: %s", secret, raw)
		}
	}
	if e.Tags["where"] != "GET /users/:id" || !strings.Contains(string(raw), "no answer for") {
		t.Errorf("report misses the route or the error: %s", raw)
	}
}
