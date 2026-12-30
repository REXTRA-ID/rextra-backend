package cv

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
)

func ptr(i int) *int { return &i }

func item(id, start, original string, included bool, bullets ...string) entity.CVItem {
	return entity.CVItem{ActivityID: id, Section: "project", Title: "T" + id, Name: "N" + id, Start: start, Original: original, Bullets: bullets, Included: included}
}

func ids(items []entity.CVItem, included bool) string {
	var out []string
	for _, it := range items {
		if it.Included == included {
			out = append(out, it.ActivityID)
		}
	}
	return strings.Join(out, " ")
}

func TestEvidenceOnlyHoldsWhatTheUserHas(t *testing.T) {
	doc := goodDoc()
	doc.Content.Skills.Tools = []string{"Redis"}
	proof := entity.PortfolioActivity{ID: uuid.New(), Name: "Kursus", Activities: "Belajar Kafka.", StartDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	other := entity.PortfolioActivity{ID: uuid.New(), Name: "Paduan suara", Activities: "Bernyanyi."}
	items, reqs := evidence(doc, []entity.PortfolioActivity{proof, other}, []entity.CVJobRequirement{
		req("Golang", "tool"), req("Redis", "tool"), req("Kafka", "tool"), req("Kubernetes", "tool"), req("Usia 25 tahun", "other")})
	if len(items) != 2 || items[0].ActivityID != proof.ID.String() || items[0].Included || len(doc.Content.Items) != 1 {
		t.Fatalf("items %+v", items)
	}
	raw, _ := json.Marshal(reqs)
	if len(reqs) != 3 || strings.Contains(string(raw), "Kubernetes") || strings.Contains(string(raw), "Usia") {
		t.Fatalf("%s", raw)
	}
	if len(reqs[1].ItemIDs) != 0 || reqs[2].ItemIDs[0] != proof.ID.String() || !proven(reqs) || proven(reqs[1:2]) {
		t.Fatalf("%s", raw)
	}
}

func TestApplyTailoredSelection(t *testing.T) {
	content := func() *entity.CVContent {
		return &entity.CVContent{Items: []entity.CVItem{
			item("new", "2026-01", "Figma", false), item("a", "2025-05", "SQL", true, "x"), item("b", "2025-04", "", true, "x"),
			item("off", "2025-03", "SQL", false, "x"), item("only", "2025-02", "Kafka", false, "x"),
			item("c", "2025-01", "", true, "x"), item("d", "2024-12", "", true, "x"), item("e", "2024-11", "", true, "x")}}
	}
	known := map[string]bool{"a": true, "b": true, "off": true, "only": true, "c": true, "d": true, "e": true}
	reqs := []AITailorRequirement{{Label: "SQL", ItemIDs: []string{"a", "off"}}, {Label: "Kafka", ItemIDs: []string{"only"}}, {Label: "Figma", ItemIDs: []string{"new", "a"}}}
	for name, tc := range map[string]struct {
		relevant []string
		want     string
	}{
		"proof stays, off stays off, sole proof returns": {[]string{"b", "off"}, "a b only"},
		"later activity joins when it fits":              {[]string{"new", "b", "c"}, "new a b only c"},
		"never fewer than three":                         {[]string{"zz"}, "a b only"},
		"no opinion keeps the selection":                 {nil, "a b only c d e"},
	} {
		c := content()
		job := applyTailored(c, known, reqs, AITailorResponse{Relevant: tc.relevant}, "", "X")
		if got := ids(c.Items, true); got != tc.want || job == nil {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestApplyTailoredTexts(t *testing.T) {
	doc := goodDoc()
	c := doc.Content
	c.Items = []entity.CVItem{item("a", "2025-01", "", true, "Satu", "Dua")}
	c.Summary.Text = "Mahasiswa yang menuju posisi backend engineer. Membuat API."
	known := map[string]bool{"a": true}
	if applyTailored(&c, known, nil, AITailorResponse{Relevant: []string{"a"}, Bullets: []AITailoredBullet{
		{ID: "a", Index: ptr(9), Text: "x"}, {ID: "zz", Text: "x"}, {ID: "a", Index: ptr(0), Text: "Satu"}}}, "Backend Engineer", "Golang Developer") != nil {
		t.Fatal("nothing useful changed")
	}
	job := applyTailored(&c, known, nil, AITailorResponse{Bullets: []AITailoredBullet{
		{ID: "a", Text: "Baru"}, {ID: "a", Index: ptr(1), Text: "Dua lebih jelas"}, {ID: "a", Text: "Baru lagi"}}}, "Backend Engineer", "Golang Developer")
	if got := strings.Join(c.Items[0].Bullets, "|"); got != "Baru|Satu|Dua lebih jelas" {
		t.Fatalf("bullets %q", got)
	}
	if c.Summary.Text != "Mahasiswa yang menuju posisi Golang Developer. Membuat API." || len(job.Changes) != 3 || job.Changes[0].ActivityID != "summary" || job.Changes[2].Before != "Dua" {
		t.Fatalf("%q %+v", c.Summary.Text, job.Changes)
	}
}

type fakeTailor struct {
	fakeReader
	tailored int
	tailErr  error
	same     bool
	got      AITailorRequest
}

func (f *fakeTailor) Tailor(_ context.Context, r AITailorRequest) (AITailorResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tailored++
	f.got = r
	if f.tailErr != nil || f.same {
		return AITailorResponse{}, f.tailErr
	}
	return AITailorResponse{Summary: "Mahasiswa Statistika untuk Data Analyst. Mengolah data dengan SQL.", Relevant: []string{r.Items[0].ID},
		Bullets: []AITailoredBullet{{ID: r.Items[0].ID, Index: ptr(0), Text: "Mengolah data dengan SQL"}}, Rejected: 1}, nil
}

func tailorSetup(t *testing.T, balance int64) (*Service, *fakeTailor, fixture, uuid.UUID, uuid.UUID) {
	db := testDB(t)
	f := newAchiever(t, db, 5, 5+balance)
	must(t, db.Model(&entity.PortfolioActivity{}).Where("user_id = ?", f.user).Update("activities", "Mengolah data dengan SQL").Error)
	ai := &fakeTailor{}
	svc := NewService(db, ai)
	doc, _, err := svc.Create(context.Background(), f.user, createReq())
	must(t, err)
	fit, err := svc.CheckJob(context.Background(), f.user, doc.ID, jobReq())
	must(t, err)
	if fit.Tailor != TailorReady || fit.TailorCost != 4 || fit.VersionID != "" {
		t.Fatalf("%+v", fit)
	}
	return svc, ai, f, doc.ID, fit.ID
}

func tailorReq() TailorRequest { return TailorRequest{RequestID: uuid.NewString()} }

func TestTailorMakesAPaidVersionAndLeavesTheSource(t *testing.T) {
	svc, ai, f, doc, check := tailorSetup(t, 10)
	ctx := context.Background()
	source, err := svc.Get(ctx, f.user, doc)
	must(t, err)
	r := tailorReq()
	v, created, err := svc.TailorJob(ctx, f.user, doc, check, r)
	must(t, err)
	if !created || v.ID == doc || v.TargetPosition != "Data Analyst" || v.Title != "Data Analyst · PT Contoh" || balance(t, f.db, f.user) != 6 {
		t.Fatalf("%+v balance %d", v, balance(t, f.db, f.user))
	}
	raw, _ := json.Marshal(ai.got)
	for _, private := range []string{"Sari Uji", "081234", "github.com", "Universitas Uji", "3,61", "Tableau", "PT Contoh"} {
		if strings.Contains(string(raw), private) {
			t.Errorf("%q was sent to the AI", private)
		}
	}
	after, err := svc.Get(ctx, f.user, doc)
	must(t, err)
	if a, b := mustJSON(t, source), mustJSON(t, after); a != b {
		t.Fatalf("the source changed:\n%s\n%s", a, b)
	}
	if again, created, err := svc.TailorJob(ctx, f.user, doc, check, r); err != nil || created || again.ID != v.ID || balance(t, f.db, f.user) != 6 {
		t.Fatalf("retry: %v %v", created, err)
	}
	var ledger entity.TokenLedger
	must(t, f.db.Where("reference_id = ?", v.ID).First(&ledger).Error)
	if ledger.Amount != 4 || ledger.BalanceBefore != 10 || ledger.BalanceAfter != 6 {
		t.Fatalf("%+v", ledger)
	}
	if fit, err := svc.JobFit(ctx, f.user, doc, check, 0); err != nil || fit.VersionID != v.ID.String() {
		t.Fatalf("%+v %v", fit, err)
	}
	if fit, err := svc.JobFit(ctx, f.user, doc, check, 1); err != nil || fit.VersionID != "" {
		t.Fatalf("another position has no version: %+v %v", fit, err)
	}

	// Saving keeps the job, and the version outlives its source.
	saved, err := svc.Update(ctx, f.user, v.ID, UpdateRequest{Title: v.Title, Content: v.Content})
	must(t, err)
	if saved.Job == nil || len(saved.Job.Changes) != 2 || saved.Job.Rejected != 1 {
		t.Fatalf("%+v", saved.Job)
	}
	must(t, svc.Delete(ctx, f.user, doc))
	fit, err := svc.JobFit(ctx, f.user, v.ID, v.Job.CheckID, 0)
	must(t, err)
	if fit.Tailor != TailorIsVersion || len(fit.Positions) != 1 || fit.ChecksLeft != MaxJobChecks {
		t.Fatalf("%+v", fit)
	}
	if _, _, err := svc.TailorJob(ctx, f.user, v.ID, v.Job.CheckID, tailorReq()); failureOf(err).Code != "already_version" {
		t.Fatalf("err = %v", err)
	}
	list, err := svc.List(ctx, f.user)
	must(t, err)
	if len(list) != 1 || !list[0].ForJob || list[0].Company != "PT Contoh" {
		t.Fatalf("%+v", list)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return string(b)
}

func TestTailorIsFreeWhenNothingIsMade(t *testing.T) {
	svc, ai, f, doc, check := tailorSetup(t, 10)
	ctx := context.Background()
	want := func(code string, calls int) {
		t.Helper()
		_, _, err := svc.TailorJob(ctx, f.user, doc, check, tailorReq())
		if failureOf(err).Code != code || balance(t, f.db, f.user) != 10 || ai.tailored != calls {
			t.Fatalf("err = %v, calls %d", err, ai.tailored)
		}
	}
	ai.tailErr = errors.New("down")
	want("cv_ai_unavailable", 1)
	ai.tailErr, ai.same = nil, true
	want("no_changes", 2)
	must(t, f.db.Model(&entity.PortfolioActivity{}).Where("user_id = ?", f.user).Update("activities", "Bernyanyi").Error)
	// SQL is still in the skill list, but no activity shows it.
	want("no_evidence", 2)
	if n := countRows(t, f.db, &entity.CVDocument{}, "user_id = ?", f.user); n != 1 {
		t.Fatalf("documents = %d", n)
	}
}

func TestTailorNeedsFourTokens(t *testing.T) {
	svc, ai, f, doc, check := tailorSetup(t, 3)
	_, _, err := svc.TailorJob(context.Background(), f.user, doc, check, tailorReq())
	if e := failureOf(err); e.Code != "insufficient_tokens" || !strings.Contains(e.Message, "Butuh 4 token, saldomu 3") || ai.tailored != 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestTheSameTailorRequestAtOnceIsChargedOnce(t *testing.T) {
	svc, _, f, doc, check := tailorSetup(t, 12)
	r := tailorReq()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := svc.TailorJob(context.Background(), f.user, doc, check, r); err != nil {
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	if b, n := balance(t, f.db, f.user), countRows(t, f.db, &entity.CVDocument{}, "user_id = ?", f.user); b != 8 || n != 2 {
		t.Fatalf("balance %d documents %d", b, n)
	}
	if n := countRows(t, f.db, &entity.CVJobCheck{}, "user_id = ?", f.user); n != 2 {
		t.Fatalf("checks = %d", n)
	}
}

func TestQualityOfAVersionUsesTheJobAd(t *testing.T) {
	svc, _, f, doc, check := tailorSetup(t, 10)
	ctx := context.Background()
	v, _, err := svc.TailorJob(ctx, f.user, doc, check, tailorReq())
	must(t, err)
	r, err := svc.Quality(ctx, f.user, v.ID)
	must(t, err)
	k := criterion(t, r, "keywords")
	if !strings.Contains(k.Analysis, "1 dari 2 skill yang diminta lowongan") || k.Status != StatusGood || strings.Contains(k.Title+k.Why+k.Analysis, "Kamus") {
		t.Fatalf("%+v", k)
	}
	if r.ReviewsLeft != MaxReviews {
		t.Fatalf("reviews left = %d", r.ReviewsLeft)
	}
}

func TestTailorHTTP(t *testing.T) {
	svc, _, f, doc, check := tailorSetup(t, 10)
	app := router(svc, f.user)
	base := "/api/v1/cv-documents/" + doc.String() + "/job-checks/"
	path := base + check.String() + "/tailor"
	r := tailorReq()
	r.TargetPosition = "Junior Data Analyst"
	rec, body := call(app, http.MethodPost, path, r)
	if rec.Code != http.StatusCreated {
		t.Fatalf("post = %d %v", rec.Code, body)
	}
	data := body["data"].(map[string]any)
	if data["target_position"] != "Junior Data Analyst" || data["job"].(map[string]any)["company"] != "PT Contoh" || data["layouts"] == nil {
		t.Fatalf("%v", data)
	}
	if rec, _ = call(app, http.MethodPost, path, r); rec.Code != http.StatusOK {
		t.Errorf("retry = %d", rec.Code)
	}
	if rec, _ = call(router(svc, uuid.New()), http.MethodPost, path, tailorReq()); rec.Code != http.StatusNotFound {
		t.Errorf("another user = %d", rec.Code)
	}
	for _, p := range []string{base + "x/tailor", base + uuid.NewString() + "/tailor"} {
		if rec, _ = call(app, http.MethodPost, p, tailorReq()); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d", p, rec.Code)
		}
	}
	for _, bad := range []TailorRequest{{}, {RequestID: uuid.NewString(), TargetPosition: strings.Repeat("a", 151)}} {
		if rec, _ = call(app, http.MethodPost, path, bad); rec.Code != http.StatusBadRequest {
			t.Errorf("bad request = %d", rec.Code)
		}
	}
	if rec, _ = call(app, http.MethodPost, path, TailorRequest{RequestID: uuid.NewString(), Position: 5}); rec.Code != http.StatusNotFound {
		t.Errorf("position = %d", rec.Code)
	}
}
