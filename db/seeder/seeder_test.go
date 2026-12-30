package seeders

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func names(fs []func(*gorm.DB) error) string {
	var out []string
	for _, f := range fs {
		n := runtime.FuncForPC(reflect.ValueOf(f).Pointer()).Name()
		out = append(out, n[strings.LastIndex(n, ".")+1:])
	}
	return strings.Join(out, " ")
}

// The demo accounts have a password that is written in the code, and the demo
// promos give up to 99% off.
func TestDemoDataOnlyInDevelopment(t *testing.T) {
	for _, mode := range []string{"", "production", "staging"} {
		t.Setenv("APP_MODE", mode)
		if got := names(chosen()); strings.Contains(got, "SeederUser") || strings.Contains(got, "SeedPromos") || !strings.Contains(got, "SeederMembershipPlan") {
			t.Errorf("mode %q: %s", mode, got)
		}
	}
	t.Setenv("APP_MODE", "development")
	if got := names(chosen()); !strings.HasPrefix(got, "SeederUser ") || !strings.Contains(got, "SeedPromos") {
		t.Errorf("development: %s", got)
	}
}
