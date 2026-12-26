package service

import (
	"regexp"
	"testing"
)

func TestNewVoucherCodeFormat(t *testing.T) {
	re := regexp.MustCompile(`^REXTRA-[2-9A-HJKMNP-Z]{4}-[2-9A-HJKMNP-Z]{4}-[2-9A-HJKMNP-Z]{4}$`)
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		code, err := NewVoucherCode("REXTRA")
		if err != nil {
			t.Fatal(err)
		}
		if !re.MatchString(code) {
			t.Fatalf("bad code %q", code)
		}
		if seen[code] {
			t.Fatalf("duplicate code %q", code)
		}
		seen[code] = true
	}
}

func TestNewVoucherCodeRejectsBadPrefix(t *testing.T) {
	for _, p := range []string{"", "rextra", "TOO-LONG", "ABCDEFGHIJK"} {
		if _, err := NewVoucherCode(p); err == nil {
			t.Errorf("prefix %q: want error", p)
		}
	}
}

func TestNormalizeVoucherCode(t *testing.T) {
	if got := NormalizeVoucherCode(" rextra-abcd-efgh-jkmn "); got != "REXTRA-ABCD-EFGH-JKMN" {
		t.Fatalf("got %q", got)
	}
	if got := NormalizeVoucherCode("rextra - abcd -efgh-jkmn"); got != "REXTRA-ABCD-EFGH-JKMN" {
		t.Fatalf("got %q", got)
	}
}
