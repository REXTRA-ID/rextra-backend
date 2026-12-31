package mailer

import (
	"bytes"
	"strings"
	"testing"
)

func resetPage() Page {
	return Page{
		Rexi: RexiLock, Title: "Buat kata sandi baru", Preview: "Tautannya berlaku 24 jam.", Name: "Sari <b>",
		Text:   []string{"Satu & dua."},
		Button: Button{"Buat kata sandi baru", "https://api.contoh.id/api/v1/auth/reset?token=abc.def-1_2"},
		Rows:   []Row{{"Total", "Rp13.000"}},
		Note:   "Abaikan email ini.",
	}
}

func TestPageCarriesItsPicturesAndLink(t *testing.T) {
	var raw bytes.Buffer
	m := Mailer{emailConfig: &EmailConfig{AuthEmail: "uji@example.com", SenderName: "REXTRA"}}.
		SetPage(resetPage()).Attach("faktur.pdf", []byte("%PDF-uji"))
	if m.Error != nil {
		t.Fatal(m.Error)
	}
	const link = "https://api.contoh.id/api/v1/auth/reset?token=abc.def-1_2"
	for _, want := range []string{
		`lang="id"`, "Halo, Sari &lt;b&gt;", "Satu &amp; dua.", `href="` + link + `"`, ">" + link + "<",
		`src="cid:logo.png"`, `alt="REXTRA"`, `src="cid:rexi-aman.png"`, "Rp13.000", "Abaikan email ini.", "0813 3887 458",
	} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("the email misses %q", want)
		}
	}
	// Gmail drops pictures written into the page itself.
	if strings.Contains(m.Body, "data:image") {
		t.Error("a picture is inlined as data:")
	}

	if _, err := m.message("sari@example.com", "Uji").WriteTo(&raw); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"multipart/related", "Content-ID: <logo.png>", "Content-ID: <rexi-aman.png>", `filename="faktur.pdf"`} {
		if !strings.Contains(raw.String(), want) {
			t.Errorf("the message misses %q", want)
		}
	}
	if strings.Contains(raw.String(), "rexi-surat.png") {
		t.Error("the message carries a picture it does not show")
	}
	if raw.Len() > 200<<10 {
		t.Errorf("the message is %d KB", raw.Len()>>10)
	}
}

func TestPageLeavesOutWhatIsNotGiven(t *testing.T) {
	m := Mailer{}.SetPage(Page{Rexi: RexiDocument, Title: "Faktur"})
	if m.Error != nil {
		t.Fatal(m.Error)
	}
	for _, not := range []string{"href=\"\"", "salin alamat", "<no value>", "ZgotmplZ"} {
		if strings.Contains(m.Body, not) {
			t.Errorf("the email shows %q", not)
		}
	}
	if !strings.Contains(m.Body, "Halo, Sobat REXTRA") {
		t.Error("an account without a name is not greeted")
	}
}

func TestSendStopsWhenThePageFailed(t *testing.T) {
	if m := (Mailer{}).SetPage(Page{Rexi: "tidak-ada.png"}).Send("sari@example.com", "Uji"); m.Error == nil {
		t.Error("an unknown picture was accepted")
	}
}
