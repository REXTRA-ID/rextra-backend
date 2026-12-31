package mailer

import (
	"strings"
	"testing"
)

func TestVerificationEmailIsIndonesian(t *testing.T) {
	const link = "https://api.contoh.id/api/v1/auth/verify?token=abc.def-1_2"
	m := Mailer{}.MakeMail("template/verification_email.html", map[string]any{"Fullname": "Sari <b>", "Verify": link})
	if m.Error != nil {
		t.Fatal(m.Error)
	}
	for _, want := range []string{`<html lang="id">`, "Halo, Sari &lt;b&gt;", `href="` + link + `"`, ">" + link + "<", "24 jam"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, old := range []string{"Verify", "Hello", "click"} {
		if strings.Contains(m.Body, old) {
			t.Errorf("still says %q", old)
		}
	}
}

func TestResetEmailSaysOtherDevicesAreSignedOut(t *testing.T) {
	m := Mailer{}.MakeMail("template/forget_password_email.html", map[string]any{"Fullname": "Sari", "Link": "https://contoh.id"})
	if m.Error != nil {
		t.Fatal(m.Error)
	}
	if !strings.Contains(m.Body, "keluar dari semua perangkat") {
		t.Error("the email does not say that every device is signed out")
	}
}
