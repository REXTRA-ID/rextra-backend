package config

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestHealthy(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/siap" {
			status = http.StatusNotFound
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	t.Setenv("APP_HOST", "0.0.0.0")
	t.Setenv("APP_PORT", u.Port())

	if err := Healthy(); err != nil {
		t.Errorf("server is ready: %v", err)
	}
	status = http.StatusServiceUnavailable
	if Healthy() == nil {
		t.Error("the database does not answer, yet healthy")
	}
	srv.Close()
	if Healthy() == nil {
		t.Error("nothing listens, yet healthy")
	}
}
