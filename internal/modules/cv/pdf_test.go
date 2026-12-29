package cv

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"rextra-backend/internal/entity"
)

func sampleDoc(n int, relevantEvery int, bullets int, category string) *entity.CVDocument {
	c := entity.CVContent{
		Contact:   entity.CVContact{Name: "Sari Uji", Email: "sari@example.com", Phone: "081234", City: "Bandung"},
		Links:     []entity.CVLink{{Platform: "github", Label: "GitHub", URL: "https://github.com/sari"}},
		Summary:   entity.CVSummary{Text: "Mahasiswa Statistika yang mengolah data penjualan."},
		Education: []entity.CVEducation{{Level: "S1", Institution: "Universitas Uji", Program: "Statistika", Start: "2022-08", Ongoing: true, GPA: "3,61"}},
		Skills:    entity.CVSkills{Hard: []string{"SQL"}, Tools: []string{"Python"}},
		Languages: []entity.CVSpokenLanguage{{Name: "Bahasa Indonesia", Level: "Penutur asli"}},
	}
	for i := 0; i < n; i++ {
		var bs []string
		for j := 0; j < bullets; j++ {
			bs = append(bs, fmt.Sprintf("Poin %d-%d: menyusun laporan analisis penjualan mingguan dengan Python dan SQL untuk tim pemasaran dan keuangan", i, j))
		}
		c.Items = append(c.Items, entity.CVItem{
			ActivityID: fmt.Sprintf("act-%02d", i), Category: category, Section: Sections[category],
			Title: fmt.Sprintf("Peran %02d", i), Name: fmt.Sprintf("Kegiatan %02d", i), Organization: "PT Contoh",
			Start: fmt.Sprintf("20%02d-01", 10+i), End: fmt.Sprintf("20%02d-06", 10+i),
			Bullets: bs, Relevant: relevantEvery > 0 && i%relevantEvery == 0, Included: true,
		})
	}
	return &entity.CVDocument{Language: "id", TargetPosition: "Data Analyst", Content: c}
}

func TestShortCVIsOnePageInReadingOrder(t *testing.T) {
	out, layout, err := Render(sampleDoc(3, 1, 3, "Magang"), VariantATS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if layout.Pages != 1 || layout.PagesAllowed != 1 || len(layout.Trimmed) != 0 || layout.BulletsCut {
		t.Fatalf("layout = %+v", layout)
	}
	order := []string{"Sari Uji", "sari@example.com | 081234 | Bandung", "GitHub: github.com/sari", "Ringkasan", "Pendidikan",
		"Statistika \x97 Universitas Uji", "IPK 3,61", "Pengalaman", "Peran 02 \x97 PT Contoh", "Jan 2012 \x96 Jun 2012",
		"Peran 01", "Peran 00", "Skill", "Hard skill: SQL", "Bahasa", `Bahasa Indonesia \(Penutur asli\)`}
	at := 0
	for _, s := range order {
		i := bytes.Index(out[at:], []byte(s))
		if i < 0 {
			t.Fatalf("%q missing or out of order", s)
		}
		at += i
	}
}

func TestLongCVWithFourRelevantUsesAtMostTwoPages(t *testing.T) {
	out, layout, err := Render(sampleDoc(20, 1, 6, "Proyek"), VariantATS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if layout.PagesAllowed != 2 || layout.Pages != 2 || !layout.BulletsCut || len(layout.Trimmed) == 0 {
		t.Fatalf("layout = %+v", layout)
	}
	if layout.Trimmed[0].ActivityID != "act-00" || layout.Trimmed[0].Reason != "oldest_relevant" {
		t.Fatalf("trimmed first = %+v", layout.Trimmed[0])
	}
	if bytes.Contains(out, []byte("Peran 00 ")) || !bytes.Contains(out, []byte("Peran 19")) {
		t.Fatal("oldest activity should be the one left out")
	}
}

func TestFewRelevantKeepsOnePageAndDropsNotRelevantFirst(t *testing.T) {
	// Every 7th of 12 is relevant: act-00 and act-07, fewer than four.
	_, layout, err := Render(sampleDoc(12, 7, 4, "Magang"), VariantATS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if layout.PagesAllowed != 1 || layout.Pages != 1 {
		t.Fatalf("layout = %+v", layout)
	}
	for _, tr := range layout.Trimmed {
		if tr.Reason != "not_relevant" || tr.ActivityID == "act-00" || tr.ActivityID == "act-07" {
			t.Fatalf("trimmed = %+v", layout.Trimmed)
		}
	}
}

func TestRelevantCertificatesDoNotUnlockTwoPages(t *testing.T) {
	_, layout, err := Render(sampleDoc(10, 1, 4, "Sertifikasi"), VariantATS, nil)
	if err != nil || layout.PagesAllowed != 1 || layout.Pages != 1 {
		t.Fatalf("layout = %+v, %v", layout, err)
	}
}

func TestExcludedActivitiesAreLeftOut(t *testing.T) {
	doc := sampleDoc(3, 1, 2, "Magang")
	doc.Content.Items[1].Included = false
	out, layout, err := Render(doc, VariantATS, nil)
	if err != nil || bytes.Contains(out, []byte("Peran 01")) || len(layout.Trimmed) != 0 {
		t.Fatalf("excluded item printed or reported: %v", err)
	}
}

func TestEnglishHeadings(t *testing.T) {
	doc := sampleDoc(1, 1, 1, "Proyek")
	doc.Language = "en"
	doc.Content.Education[0].Ongoing = true
	out, _, err := Render(doc, VariantATS, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Summary", "Education", "Projects", "GPA 3,61", "Aug 2022 \x96 Present", "Technical skills: SQL", "Languages"} {
		if !bytes.Contains(out, []byte(s)) {
			t.Fatalf("%q missing", s)
		}
	}
}

func TestCharactersOutsideTheFontAreHandled(t *testing.T) {
	if got := clean("Kerja “tim” – naik 50% → target ✓ 😀 日本\nbaris"); got != "Kerja “tim” – naik 50% -> target baris" {
		t.Fatalf("clean = %q", got)
	}
	doc := sampleDoc(1, 1, 1, "Proyek")
	doc.Content.Items[0].Bullets = []string{"Kerja “tim” – naik 50% → target 😀 日本"}
	out, _, err := Render(doc, VariantATS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("Kerja \x93tim\x94 \x96 naik 50% -> target")) {
		t.Fatal("bullet text not encoded as cp1252")
	}
	if strings.Contains(string(out), "target ..") {
		t.Fatal("unsupported characters printed as dots")
	}
}
