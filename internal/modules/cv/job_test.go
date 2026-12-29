package cv

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
)

func req(label, kind string, terms ...string) entity.CVJobRequirement {
	return entity.CVJobRequirement{Label: label, Quote: label, Kind: kind, Priority: "required", Terms: terms}
}

func TestMatchRequirement(t *testing.T) {
	doc := goodDoc()
	c := &doc.Content
	c.Items[0].Original = "Membuat API. Menulis dokumentasi dengan Swagger setiap minggu."
	c.Items = append(c.Items, entity.CVItem{ActivityID: "a2", Section: "project", Title: "Lomba UX", Name: "Lomba UX",
		Original: "Riset pengguna untuk 5 orang", Bullets: []string{"Riset pengguna untuk 5 orang"}})
	c.Skills.Hard = []string{"Golang", "Redis"}
	c.Languages = []entity.CVSpokenLanguage{{Name: "Bahasa Inggris", Level: "Aktif"}}
	later := []entity.PortfolioActivity{{ID: uuid.New(), Name: "Kursus Kafka", Activities: "Belajar streaming dengan Kafka."}}

	for name, tc := range map[string]struct {
		r                      entity.CVJobRequirement
		status, evidence, hint string
	}{
		"in a bullet":             {req("PostgreSQL", "tool"), JobInCV, "Membuat 3 API dengan Golang dan PostgreSQL", ""},
		"by a term":               {req("Go", "tool", "Golang"), JobInCV, "Membuat 3 API dengan Golang dan PostgreSQL", ""},
		"by a known synonym":      {req("Postgres", "tool"), JobInCV, "Membuat 3 API dengan Golang dan PostgreSQL", ""},
		"only in the skill list":  {req("Redis", "tool"), JobInCV, "", "daftar skill"},
		"in the original text":    {req("Swagger", "tool"), JobInPortfolio, "Menulis dokumentasi dengan Swagger setiap minggu", "poin"},
		"in a switched off item":  {req("User research", "skill", "riset pengguna"), JobInPortfolio, "Riset pengguna untuk 5 orang", "Nyalakan"},
		"added after the draft":   {req("Kafka", "tool"), JobInPortfolio, "Belajar streaming dengan Kafka", "belum ada di draf"},
		"nowhere":                 {req("Kubernetes", "tool"), JobMissing, "", ""},
		"part of a label":         {req("Riset & API Kualitas", "skill"), JobMissing, "", ""},
		"language listed":         {req("Fluent in English", "language"), JobInCV, "Bahasa Inggris (Aktif)", ""},
		"language not listed":     {req("Bahasa Mandarin", "language"), JobMissing, "", ""},
		"unknown language":        {req("Bahasa daerah", "language"), JobSelf, "", ""},
		"students are welcome":    {req("Mahasiswa S1 Informatika", "education"), JobInCV, "S1 Informatika", ""},
		"graduates only":          {req("Lulusan S1 Informatika", "education"), JobSelf, "", "masih kuliah"},
		"a higher degree":         {req("Mahasiswa S2 Informatika", "education"), JobSelf, "", ""},
		"another major":           {req("Mahasiswa S1 Akuntansi", "education"), JobSelf, "", ""},
		"any major, lower degree": {req("Mahasiswa minimal D3 semua jurusan", "education"), JobInCV, "S1 Informatika", ""},
		"a GPA":                   {req("Mahasiswa S1 Informatika IPK 3.5", "education"), JobSelf, "", ""},
		"years of experience":     {req("Minimal 1 tahun Golang", "experience"), JobSelf, "", ""},
		"other":                   {req("Penempatan Surabaya", "other"), JobSelf, "", ""},
	} {
		got := matchRequirement(tc.r, doc, later)
		if got.Status != tc.status || got.Evidence != tc.evidence || !strings.Contains(got.Hint, tc.hint) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestFitCountsOnlyWhatACVCanShow(t *testing.T) {
	doc := goodDoc()
	check := &entity.CVJobCheck{Language: "en", Positions: entity.CVJobPositions{{Title: "Backend", Requirements: []entity.CVJobRequirement{
		req("Golang", "tool"), req("Kubernetes", "tool"), req("Usia maksimal 25 tahun", "other")}}}}
	f := fitOf(check, doc, nil, 0)
	if f.Met != 1 || f.Total != 2 || !f.Enough || !f.LanguageDiffers || len(f.Requirements) != 3 {
		t.Fatalf("%+v", f)
	}
	check.Positions[0].Requirements = check.Positions[0].Requirements[1:]
	if f := fitOf(check, doc, nil, 0); f.Met != 0 || f.Enough {
		t.Fatalf("%+v", f)
	}
}

func TestPaymentWarning(t *testing.T) {
	for text, want := range map[string]bool{
		"Peserta wajib membayar biaya pendaftaran Rp150.000.":                                 true,
		"Uang seragam sebesar Rp300.000 ditransfer sebelum interview.":                        true,
		"Biaya administrasi Rp50.000 dibayar di awal":                                         true,
		"Rekrutmen ini tidak dipungut biaya pendaftaran apa pun.":                             false,
		"Tanpa biaya pendaftaran.":                                                            false,
		"Biaya pelatihan Rp5 juta ditanggung perusahaan.":                                     false,
		"Mencatat biaya administrasi dan laporan pajak.":                                      false,
		"Membayar tagihan vendor tepat waktu.":                                                false,
		"Hati-hati penipuan. Kami tidak pernah meminta kandidat membayar biaya administrasi.": false,
	} {
		if got := asksForPayment(text); got != want {
			t.Errorf("%q = %v", text, got)
		}
	}
}

func TestMaskContacts(t *testing.T) {
	got := maskContacts("Kirim ke hrd.pt@contoh.co.id atau WA 0812-3456-7890 / +62 812 3456 7890, wa.me/6281234567890. Gaji Rp5.000.000 - 7.000.000, 0-2 tahun, S1.")
	for _, private := range []string{"hrd.pt", "3456", "81234567890"} {
		if strings.Contains(got, private) {
			t.Errorf("%q left in %q", private, got)
		}
	}
	for _, keep := range []string{"Rp5.000.000 - 7.000.000", "0-2 tahun", "S1"} {
		if !strings.Contains(got, keep) {
			t.Errorf("%q lost in %q", keep, got)
		}
	}
}

type fakeReader struct {
	fakeAI
	mu    sync.Mutex
	reads int
	err   error
	empty bool
	last  AIJobRequest
}

func (f *fakeReader) ReadJob(_ context.Context, r AIJobRequest) (AIJobResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	f.last = r
	if f.err != nil || f.empty {
		return AIJobResponse{Positions: entity.CVJobPositions{}}, f.err
	}
	return AIJobResponse{Company: "PT Contoh", Language: "id", Positions: entity.CVJobPositions{
		{Title: "Data Analyst", Requirements: []entity.CVJobRequirement{req("SQL", "tool"), req("Tableau", "tool")}},
		{Title: "Admin", Requirements: []entity.CVJobRequirement{req("Excel", "tool")}},
	}}, nil
}

var adText = strings.TrimSpace("PT Contoh membuka lowongan Data Analyst. Kualifikasi: menguasai SQL dan Tableau. " + strings.Repeat("Kirim CV ke hr@contoh.id. ", 3))

func jobReq() JobCheckRequest { return JobCheckRequest{RequestID: uuid.NewString(), Text: adText} }

func jobSetup(t *testing.T) (*Service, *fakeReader, fixture, uuid.UUID) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 5)
	ai := &fakeReader{}
	svc := NewService(db, ai)
	doc, _, err := svc.Create(context.Background(), f.user, createReq())
	must(t, err)
	return svc, ai, f, doc.ID
}

func TestCheckJobIsLimitedAndFree(t *testing.T) {
	svc, ai, f, doc := jobSetup(t)
	ctx := context.Background()
	ai.err = errors.New("down")
	if _, err := svc.CheckJob(ctx, f.user, doc, jobReq()); failureOf(err).Code != "cv_ai_unavailable" {
		t.Fatalf("err = %v", err)
	}
	ai.err, ai.empty = nil, true
	if _, err := svc.CheckJob(ctx, f.user, doc, jobReq()); failureOf(err).Code != "job_not_found" {
		t.Fatalf("err = %v", err)
	}
	ai.empty = false
	first := jobReq()
	fit, err := svc.CheckJob(ctx, f.user, doc, first)
	must(t, err)
	if fit.ChecksLeft != MaxJobChecks-1 || fit.Company != "PT Contoh" || len(fit.Positions) != 2 || fit.Met != 1 || fit.Total != 2 {
		t.Fatalf("%+v", fit)
	}
	if again, err := svc.CheckJob(ctx, f.user, doc, first); err != nil || again.ID != fit.ID || again.ChecksLeft != MaxJobChecks-1 {
		t.Fatalf("a retry must return the same check: %+v %v", again, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.CheckJob(ctx, f.user, doc, jobReq()); err != nil && failureOf(err).Code != "job_check_limit" {
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	list, err := svc.JobChecks(ctx, f.user, doc)
	must(t, err)
	if list.ChecksLeft != 0 || len(list.Checks) != MaxJobChecks || ai.reads != MaxJobChecks+2 {
		t.Fatalf("%+v reads %d", list, ai.reads)
	}
	if balance(t, f.db, f.user) != 0 {
		t.Fatal("a check must not charge tokens")
	}
	if strings.Contains(ai.last.Text, "hr@contoh.id") {
		t.Fatal("contact details were sent to the AI")
	}
}

func TestTheSameRequestTwiceAtOnceCostsOneCheck(t *testing.T) {
	svc, _, f, doc := jobSetup(t)
	r := jobReq()
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.CheckJob(context.Background(), f.user, doc, r); err != nil {
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	list, err := svc.JobChecks(context.Background(), f.user, doc)
	must(t, err)
	if len(list.Checks) != 1 || list.ChecksLeft != MaxJobChecks-1 {
		t.Fatalf("%+v", list)
	}
}

func TestUnreadableTextsAreLimitedToo(t *testing.T) {
	svc, ai, f, doc := jobSetup(t)
	ai.empty = true
	for i := 0; i < maxJobReads; i++ {
		if _, err := svc.CheckJob(context.Background(), f.user, doc, jobReq()); failureOf(err).Code != "job_not_found" {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if _, err := svc.CheckJob(context.Background(), f.user, doc, jobReq()); failureOf(err).Code != "job_check_limit" || ai.reads != maxJobReads {
		t.Fatalf("err = %v, reads %d", err, ai.reads)
	}
}

func TestFitFollowsTheCVAndThePosition(t *testing.T) {
	svc, ai, f, doc := jobSetup(t)
	ctx := context.Background()
	fit, err := svc.CheckJob(ctx, f.user, doc, jobReq())
	must(t, err)
	d, err := svc.Get(ctx, f.user, doc)
	must(t, err)
	d.Content.Skills.Tools = append(d.Content.Skills.Tools, "Tableau")
	_, err = svc.Update(ctx, f.user, doc, UpdateRequest{Title: d.Title, Content: d.Content})
	must(t, err)
	now, err := svc.JobFit(ctx, f.user, doc, fit.ID, 0)
	must(t, err)
	if now.Met != 2 || ai.reads != 1 || now.AdText != adText {
		t.Fatalf("%+v", now)
	}
	second, err := svc.JobFit(ctx, f.user, doc, fit.ID, 1)
	must(t, err)
	if second.Position != 1 || second.Total != 1 || second.Met != 0 {
		t.Fatalf("%+v", second)
	}
	if _, err := svc.JobFit(ctx, f.user, doc, fit.ID, 2); failureOf(err).Status != http.StatusNotFound {
		t.Fatalf("err = %v", err)
	}
	must(t, svc.Delete(ctx, f.user, doc))
	var left int64
	must(t, f.db.Model(&entity.CVJobCheck{}).Where("user_id = ?", f.user).Count(&left).Error)
	if left != 0 {
		t.Fatal("checks must be deleted with the CV")
	}
}

func TestJobTextIsCheckedBeforeTheAI(t *testing.T) {
	svc, ai, f, doc := jobSetup(t)
	for name, tc := range map[string]struct{ text, code string }{
		"short": {"Lowongan admin", "job_text_length"},
		"blank": {strings.Repeat(" ", 200), "job_text_length"},
		"long":  {strings.Repeat("a b ", 2001), "job_text_length"},
		"link":  {"https://contoh.id/lowongan/" + strings.Repeat("a", 120), "job_text_link"},
	} {
		r := jobReq()
		r.Text = tc.text
		if _, err := svc.CheckJob(context.Background(), f.user, doc, r); failureOf(err).Code != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	r := jobReq()
	r.RequestID = "x"
	if _, err := svc.CheckJob(context.Background(), f.user, doc, r); failureOf(err).Status != http.StatusBadRequest {
		t.Errorf("request id: %v", err)
	}
	if ai.reads != 0 {
		t.Fatal("the AI was asked")
	}
}

func TestJobHTTP(t *testing.T) {
	svc, _, f, doc := jobSetup(t)
	app := router(svc, f.user)
	base := "/api/v1/cv-documents/" + doc.String() + "/job-checks"
	rec, body := call(app, http.MethodPost, base, jobReq())
	if rec.Code != http.StatusOK {
		t.Fatalf("post = %d %v", rec.Code, body)
	}
	id := body["data"].(map[string]any)["id"].(string)
	if rec, body = call(app, http.MethodGet, base, nil); rec.Code != http.StatusOK || body["data"].(map[string]any)["check_limit"].(float64) != 3 {
		t.Fatalf("list = %d %v", rec.Code, body)
	}
	if rec, body = call(app, http.MethodGet, base+"/"+id+"?position=1", nil); rec.Code != http.StatusOK || body["data"].(map[string]any)["position"].(float64) != 1 {
		t.Fatalf("get = %d %v", rec.Code, body)
	}
	for _, bad := range []string{"/x", "/" + id + "?position=x", "/" + uuid.NewString()} {
		if rec, _ := call(app, http.MethodGet, base+bad, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d", bad, rec.Code)
		}
	}
	other := router(svc, uuid.New())
	if rec, _ := call(other, http.MethodPost, base, jobReq()); rec.Code != http.StatusNotFound {
		t.Errorf("post by another user = %d", rec.Code)
	}
	for _, p := range []string{base, base + "/" + id} {
		if rec, _ := call(other, http.MethodGet, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s by another user = %d", p, rec.Code)
		}
	}
	doc2, err := svc.Get(context.Background(), f.user, doc)
	must(t, err)
	if raw, _ := json.Marshal(doc2); strings.Contains(string(raw), "job_") {
		t.Error("counters must stay on the server")
	}
}
