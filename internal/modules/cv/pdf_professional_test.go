package cv

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/photo"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func testPhoto(t *testing.T) []byte {
	t.Helper()
	img, err := photo.Prepare(pngBytes(t, 600, 800), photoShape)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestProfessionalEmbedsPhotoAndPoppins(t *testing.T) {
	out, layout, err := Render(sampleDoc(3, 1, 3, "Magang"), VariantProfessional, testPhoto(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/Subtype /Image", "/BaseFont /utf8poppins", "/ToUnicode"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Fatalf("%q missing", want)
		}
	}
	if layout.Pages != 1 || layout.PagesAllowed != 1 {
		t.Fatalf("layout = %+v", layout)
	}
	ats, _, _ := Render(sampleDoc(3, 1, 3, "Magang"), VariantATS, testPhoto(t))
	if bytes.Contains(ats, []byte("/Subtype /Image")) || bytes.Contains(ats, []byte("poppins")) {
		t.Fatal("ATS must stay without photo and in a standard font")
	}
}

func TestProfessionalWithoutPhotoStillMeasures(t *testing.T) {
	out, layout, err := Render(sampleDoc(3, 1, 3, "Magang"), VariantProfessional, nil)
	if err != nil || layout.Pages != 1 || bytes.Contains(out, []byte("/Subtype /Image")) {
		t.Fatalf("err %v layout %+v", err, layout)
	}
}

func TestProfessionalLongCVKeepsPageLimit(t *testing.T) {
	_, layout, err := Render(sampleDoc(20, 1, 6, "Proyek"), VariantProfessional, testPhoto(t))
	if err != nil || layout.PagesAllowed != 2 || layout.Pages > 2 || len(layout.Trimmed) == 0 {
		t.Fatalf("err %v layout %+v", err, layout)
	}
	_, few, _ := Render(sampleDoc(12, 6, 4, "Proyek"), VariantProfessional, nil)
	if few.PagesAllowed != 1 || few.Pages != 1 {
		t.Fatalf("few relevant: %+v", few)
	}
}

func TestProfessionalHandlesHardInput(t *testing.T) {
	doc := sampleDoc(2, 1, 2, "Magang")
	doc.Content.Contact.Name = "Sari 🚀 Uji ✓ Şükrü"
	doc.Content.Contact.Email = "sari.uji.pratama.dengan.email.yang.sangat.panjang.sekali@contoh-domain-panjang.example.com"
	doc.Content.Links = nil
	for _, p := range []string{"github", "linkedin", "behance", "portfolio"} {
		doc.Content.Links = append(doc.Content.Links, entityLink(p))
	}
	doc.Language = "en"
	if _, layout, err := Render(doc, VariantProfessional, testPhoto(t)); err != nil || layout.Pages != 1 {
		t.Fatalf("err %v layout %+v", err, layout)
	}
}

func TestLinkCarriesVariant(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret")
	doc, usr, now := uuid.New(), uuid.New(), time.Now()
	_, _, v, ok := parseLink(SignLink(doc, usr, VariantProfessional, now.Add(time.Minute)), now)
	if !ok || v != VariantProfessional {
		t.Fatalf("variant %q ok %v", v, ok)
	}
	// A link signed before variants existed is an ATS link.
	payload := doc.String() + "|" + usr.String() + "|" + "9999999999"
	legacy := b64(payload) + "." + linkSignature(payload)
	if _, _, v, ok := parseLink(legacy, now); !ok || v != VariantATS {
		t.Fatalf("legacy variant %q ok %v", v, ok)
	}
	// Swapping the variant breaks the signature.
	tampered := strings.Replace(SignLink(doc, usr, VariantATS, now.Add(time.Minute)), ".", "x.", 1)
	if _, _, _, ok := parseLink(tampered, now); ok {
		t.Fatal("tampered link accepted")
	}
	if FileName("Sari Uji", VariantProfessional) != "CV_Sari_Uji_Profesional.pdf" || FileName("", VariantProfessional) != "CV_Profesional.pdf" {
		t.Fatal("file name")
	}
}

func TestProfessionalHTTPFlow(t *testing.T) {
	t.Setenv("JWT_SECRET", "secret")
	t.Setenv("APP_URL", "http://api.test/api/v1")
	db := testDB(t)
	f := newAchiever(t, db, 4, 7)
	svc := NewService(db, &fakeAI{})
	app := router(svc, f.user)
	rec, body := call(app, http.MethodPost, "/api/v1/cv-documents", createReq())
	data := body["data"].(map[string]any)
	id := data["id"].(string)
	layouts, _ := data["layouts"].(map[string]any)
	if rec.Code != http.StatusCreated || layouts["ats"] == nil || layouts["professional"] == nil {
		t.Fatalf("create = %d %v", rec.Code, data["layouts"])
	}
	linkPath := "/api/v1/cv-documents/" + id + "/pdf-link"
	if rec, body := call(app, http.MethodPost, linkPath, map[string]string{"variant": "fancy"}); rec.Code != http.StatusUnprocessableEntity || body["error"] != "invalid_variant" {
		t.Fatalf("bad variant = %d %v", rec.Code, body)
	}
	if rec, body := call(app, http.MethodPost, linkPath, map[string]string{"variant": "professional"}); rec.Code != http.StatusConflict || body["error"] != "photo_required" {
		t.Fatalf("no photo = %d %v", rec.Code, body)
	}
	if _, err := svc.SavePhoto(context.Background(), f.user, pngBytes(t, 600, 800), PhotoChecks{Formal: true}); err != nil {
		t.Fatal(err)
	}
	rec, body = call(app, http.MethodPost, linkPath, map[string]string{"variant": "professional"})
	if rec.Code != http.StatusOK || body["data"].(map[string]any)["variant"] != "professional" {
		t.Fatalf("link = %d %v", rec.Code, body)
	}
	link, _ := url.Parse(body["data"].(map[string]any)["url"].(string))
	// The photo is deleted after the link was made: the download refuses
	// instead of rendering without it.
	rec, _ = call(app, http.MethodGet, "/api/v1/cv-documents/pdf?"+link.RawQuery, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "CV_Sari_Uji_Profesional.pdf") ||
		!bytes.Contains(rec.Body.Bytes(), []byte("/Subtype /Image")) {
		t.Fatalf("download = %d %s", rec.Code, rec.Header())
	}
	must(t, svc.DeletePhoto(context.Background(), f.user))
	if rec, body := call(app, http.MethodGet, "/api/v1/cv-documents/pdf?"+link.RawQuery, nil); rec.Code != http.StatusConflict || body["error"] != "photo_required" {
		t.Fatalf("after delete = %d %v", rec.Code, body)
	}
	// No body still means ATS.
	rec, body = call(app, http.MethodPost, linkPath, nil)
	if rec.Code != http.StatusOK || body["data"].(map[string]any)["variant"] != "ats" {
		t.Fatalf("default = %d %v", rec.Code, body)
	}
}

func entityLink(p string) entity.CVLink {
	return entity.CVLink{Platform: p, Label: linkLabels[p], URL: "https://example.com/" + p + "/sari-uji-pratama-nama-panjang"}
}

func b64(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }

// Trimming drops the fewest activities: putting the last one back no longer fits.
func TestTrimmingDropsTheFewest(t *testing.T) {
	for _, variant := range []string{VariantATS, VariantProfessional} {
		for _, doc := range []*entity.CVDocument{sampleDoc(40, 1, 6, "Proyek"), sampleDoc(14, 6, 4, "Magang")} {
			layout, err := Measure(doc, variant)
			if err != nil || layout.Pages > layout.PagesAllowed || len(layout.Trimmed) == 0 {
				t.Fatalf("%s: %v %+v", variant, err, layout)
			}
			last := layout.Trimmed[len(layout.Trimmed)-1].ActivityID
			for i := range doc.Content.Items {
				it := &doc.Content.Items[i]
				it.Included = it.ActivityID == last || !trimmedHas(layout, it.ActivityID)
			}
			if again, _ := Measure(doc, variant); len(again.Trimmed) == 0 {
				t.Fatalf("%s: %d trimmed, but one fewer also fits", variant, len(layout.Trimmed))
			}
		}
	}
}

func trimmedHas(l Layout, id string) bool {
	for _, t := range l.Trimmed {
		if t.ActivityID == id {
			return true
		}
	}
	return false
}
