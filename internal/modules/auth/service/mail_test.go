package service

import (
	"strings"
	"testing"

	mailer "rextra-backend/internal/pkg/email"
)

func TestAccountMails(t *testing.T) {
	const link = "https://api.contoh.id/x?token=a.b"
	for name, tc := range map[string]struct {
		page mailer.Page
		has  []string
	}{
		"verify": {verificationMail("Sari", link), []string{"24 jam", "Verifikasi akun", "Tidak merasa mendaftar"}},
		"reset":  {resetMail("Sari", link), []string{"24 jam", "sekali", "keluar dari semua perangkat", "Kata sandimu tidak berubah"}},
	} {
		m := mailer.Mailer{}.SetPage(tc.page)
		if m.Error != nil {
			t.Fatal(m.Error)
		}
		for _, want := range append(tc.has, "Halo, Sari", `href="`+link+`"`) {
			if !strings.Contains(m.Body, want) {
				t.Errorf("%s misses %q", name, want)
			}
		}
	}
}
