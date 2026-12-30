package config

import "testing"

func TestAddress(t *testing.T) {
	for _, c := range []struct{ host, app, port, want string }{
		{"", "", "", ":8000"},
		{"", "", "8080", ":8080"}, // Cloud Run
		{"", "8090", "8080", ":8090"},
		{"127.0.0.1", "8090", "", "127.0.0.1:8090"},
	} {
		t.Setenv("APP_HOST", c.host)
		t.Setenv("APP_PORT", c.app)
		t.Setenv("PORT", c.port)
		if got := address(); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}
