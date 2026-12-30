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

func goodDoc() *entity.CVDocument {
	return &entity.CVDocument{Language: "id", TargetPosition: "Backend Engineer", Content: entity.CVContent{
		Contact:   entity.CVContact{Name: "Sari", Email: "sari@example.com", Phone: "0812", City: "Bandung"},
		Summary:   entity.CVSummary{Text: "Mahasiswa Informatika yang menuju posisi Backend Engineer. Membuat API dengan Golang."},
		Education: []entity.CVEducation{{Level: "S1", Institution: "UGM", Program: "Informatika", Start: "2022-08", End: "2026-08", Ongoing: true}},
		Items: []entity.CVItem{{ActivityID: "a1", Section: "experience", Title: "Intern", Name: "Magang", Organization: "PT A",
			Start: "2025-01", End: "2025-06", Included: true, Original: "API", Bullets: []string{"Membuat 3 API dengan Golang dan PostgreSQL"}}},
		Skills: entity.CVSkills{Hard: []string{"Golang"}, Tools: []string{"PostgreSQL"}},
	}}
}

func reviewed(doc *entity.CVDocument, findings ...entity.CVFinding) *entity.CVDocument {
	doc.Review = &entity.CVReview{Findings: findings, Known: textKeys(&doc.Content)}
	return doc
}

func criterion(t *testing.T, r Report, key string) Criterion {
	t.Helper()
	for _, c := range r.Criteria {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("no criterion %s", key)
	return Criterion{}
}

func TestCheckGoodCV(t *testing.T) {
	r := Check(reviewed(goodDoc()), Layout{}, Keywords{Profession: "Backend Engineer", Names: []string{"Golang", "PostgreSQL"}})
	for _, c := range r.Criteria {
		if c.Status != StatusGood || len(c.Issues) != 0 {
			t.Errorf("%s = %+v", c.Key, c)
		}
		if c.Why == "" || c.Title == "" || c.Analysis == "" {
			t.Errorf("%s lacks text", c.Key)
		}
	}
	if r.Good != 7 || r.Assessed != 7 {
		t.Fatalf("good %d assessed %d", r.Good, r.Assessed)
	}
}

// The app tells the user to check a suggestion that is a translation.
func TestReportNamesTheLanguage(t *testing.T) {
	doc := goodDoc()
	doc.Language = "en"
	if r := Check(doc, Layout{}, Keywords{}); r.Language != "en" {
		t.Fatalf("language = %q", r.Language)
	}
}

func TestCheckWithoutReviewDoesNotCallWritingGood(t *testing.T) {
	r := Check(goodDoc(), Layout{}, Keywords{})
	for _, key := range []string{"summary", "experience", "keywords"} {
		if c := criterion(t, r, key); c.Status != StatusUnchecked {
			t.Errorf("%s = %s", key, c.Status)
		}
	}
	if r.Good != 4 || r.Assessed != 4 {
		t.Fatalf("good %d assessed %d", r.Good, r.Assessed)
	}
}

func TestCheckFindsEachProblem(t *testing.T) {
	for name, tc := range map[string]struct {
		key, want string
		layout    Layout
		change    func(c *entity.CVContent)
	}{
		"trimmed":        {"ats", "tidak muat", Layout{Trimmed: []Trimmed{{Title: "Lomba X"}}}, func(*entity.CVContent) {}},
		"emoji":          {"ats", "tidak bisa dicetak", Layout{}, func(c *entity.CVContent) { c.Summary.Text += " 🚀" }},
		"no city":        {"contact", "Kota", Layout{}, func(c *entity.CVContent) { c.Contact.City = " " }},
		"bad email":      {"contact", "email", Layout{}, func(c *entity.CVContent) { c.Contact.Email = "sari@" }},
		"nik":            {"contact", "NIK", Layout{}, func(c *entity.CVContent) { c.Summary.Text += " 3404012345678901" }},
		"empty summary":  {"summary", "kosong", Layout{}, func(c *entity.CVContent) { c.Summary.Text = "" }},
		"one sentence":   {"summary", "2 sampai 4 kalimat", Layout{}, func(c *entity.CVContent) { c.Summary.Text = "Suka data." }},
		"no org":         {"experience", "organisasi", Layout{}, func(c *entity.CVContent) { c.Items[0].Organization = "" }},
		"no bullets":     {"experience", "belum punya poin", Layout{}, func(c *entity.CVContent) { c.Items[0].Bullets = nil }},
		"reversed dates": {"experience", "lebih awal", Layout{}, func(c *entity.CVContent) { c.Items[0].End = "2024-01" }},
		"duty":           {"experience", "kata kerja", Layout{}, func(c *entity.CVContent) { c.Items[0].Bullets[0] = "Bertanggung jawab atas API" }},
		"long bullet":    {"experience", "200 karakter", Layout{}, func(c *entity.CVContent) { c.Items[0].Bullets[0] = strings.Repeat("Membuat ", 27) }},
		"nothing in cv":  {"experience", "Belum ada kegiatan", Layout{}, func(c *entity.CVContent) { c.Items[0].Included = false }},
		"no skills":      {"skills", "Belum ada", Layout{}, func(c *entity.CVContent) { c.Skills = entity.CVSkills{} }},
		"no proof":       {"skills", "Figma", Layout{}, func(c *entity.CVContent) { c.Skills.Hard = []string{"Figma", "Canva"} }},
		"no education":   {"education", "Belum ada", Layout{}, func(c *entity.CVContent) { c.Education = nil }},
		"no program":     {"education", "program studi", Layout{}, func(c *entity.CVContent) { c.Education[0].Program = "" }},
	} {
		doc := goodDoc()
		tc.change(&doc.Content)
		c := criterion(t, Check(reviewed(doc), tc.layout, Keywords{}), tc.key)
		var all []string
		for _, i := range c.Issues {
			all = append(all, i.Text)
			if i.Text == "" {
				t.Errorf("%s: empty issue", name)
			}
		}
		if c.Status != StatusImprove || !strings.Contains(strings.Join(all, "|"), tc.want) {
			t.Errorf("%s: %s %v", name, c.Status, all)
		}
	}
}

func TestExcludedActivityIsNotJudged(t *testing.T) {
	doc := goodDoc()
	doc.Content.Items = append(doc.Content.Items, entity.CVItem{ActivityID: "a2", Section: "experience", Title: "X", Start: "2025-01"})
	if c := criterion(t, Check(reviewed(doc), Layout{}, Keywords{}), "experience"); c.Status != StatusGood {
		t.Fatalf("%+v", c)
	}
}

func TestKeywordGap(t *testing.T) {
	doc := goodDoc()
	k := Keywords{Profession: "Backend Engineer", Names: []string{"Golang", "Message Queue (Kafka/RabbitMQ)", "Redis", "Git & Version Control"}}
	c := criterion(t, Check(doc, Layout{}, k), "keywords")
	if c.Status != StatusImprove || len(c.Issues) != 1 || !strings.Contains(c.Issues[0].Text, "Redis") || strings.Contains(c.Issues[0].Text, "Golang") {
		t.Fatalf("%+v", c)
	}
	// One of the named tools is enough for a combined keyword.
	doc.Content.Items[0].Bullets[0] += ", RabbitMQ, dan Git"
	if c := criterion(t, Check(doc, Layout{}, k), "keywords"); c.Status != StatusGood {
		t.Fatalf("%+v", c)
	}
}

func TestMentionsWholeWordsOnly(t *testing.T) {
	for _, tc := range []struct {
		text, word string
		want       bool
	}{
		{"Memakai Java", "Java", true}, {"Memakai JavaScript", "Java", false}, {"pakai c++, r", "C++", true},
		{"pakai c++, r", "R", true}, {"Golang/PostgreSQL", "postgresql", true}, {"digital", "Git", false},
	} {
		if got := mentions(tc.text, tc.word); got != tc.want {
			t.Errorf("%q in %q = %v", tc.word, tc.text, got)
		}
	}
}

// A finding belongs to one text: replacing the text removes it, and the
// suggestion itself counts as reviewed. Other new text is unchecked again.
func TestFindingFollowsItsText(t *testing.T) {
	doc := goodDoc()
	before, better := doc.Content.Items[0].Bullets[0], "Membuat 3 API Golang"
	f := entity.CVFinding{ActivityID: "a1", Before: before, Issue: "Kurang jelas.", Suggestion: better}
	reviewed(doc, f)
	doc.Review.Known = append(doc.Review.Known, textKey(better))
	c := criterion(t, Check(doc, Layout{}, Keywords{}), "experience")
	if c.Status != StatusImprove || c.Issues[0].Before != before || c.Issues[0].Suggestion != better || c.Issues[0].Title != "Intern" {
		t.Fatalf("%+v", c)
	}
	doc.Content.Items[0].Bullets[0] = better
	if c := criterion(t, Check(doc, Layout{}, Keywords{}), "experience"); c.Status != StatusGood {
		t.Fatalf("applied: %+v", c)
	}
	doc.Content.Items[0].Bullets[0] = "Teks baru"
	if c := criterion(t, Check(doc, Layout{}, Keywords{}), "experience"); c.Status != StatusUnchecked {
		t.Fatalf("new text: %+v", c)
	}
}

type fakeScorer struct {
	fakeAI
	mu       sync.Mutex
	scores   int
	scoreErr error
	last     AIScoreRequest

	lastActivity AIActivityReviewRequest
}

func (f *fakeScorer) Score(_ context.Context, req AIScoreRequest) (AIScoreResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scores++
	f.last = req
	if f.scoreErr != nil {
		return AIScoreResponse{}, f.scoreErr
	}
	return AIScoreResponse{Findings: []AIFinding{{ID: "summary", Before: req.Summary, Issue: "Terlalu umum.", Suggestion: "Baru."}}}, nil
}

func TestReviewIsLimitedAndRefundedOnFailure(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 4, 5)
	ai := &fakeScorer{}
	svc := NewService(db, ai)
	ctx := context.Background()
	doc, _, err := svc.Create(ctx, f.user, createReq())
	must(t, err)

	ai.scoreErr = errors.New("down")
	if _, err := svc.Review(ctx, f.user, doc.ID); failureOf(err).Status != http.StatusServiceUnavailable {
		t.Fatalf("err = %v", err)
	}
	r, err := svc.Quality(ctx, f.user, doc.ID)
	must(t, err)
	if r.ReviewsLeft != MaxReviews || r.ReviewedAt != nil {
		t.Fatalf("a failure must not use a review: %+v", r)
	}

	ai.scoreErr = nil
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.Review(ctx, f.user, doc.ID); err == nil {
				mu.Lock()
				okCount++
				mu.Unlock()
			} else if failureOf(err).Code != "review_limit" {
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	if okCount != MaxReviews || ai.scores != MaxReviews+1 {
		t.Fatalf("ok %d, calls %d", okCount, ai.scores)
	}
	r, err = svc.Quality(ctx, f.user, doc.ID)
	must(t, err)
	if c := criterion(t, r, "summary"); r.ReviewsLeft != 0 || r.ReviewedAt == nil || c.Issues[len(c.Issues)-1].Suggestion != "Baru." {
		t.Fatalf("%+v", r)
	}
	if balance(t, db, f.user) != 0 {
		t.Fatal("a review must not charge tokens")
	}
	sent, _ := json.Marshal(ai.last)
	for _, private := range []string{"Sari Uji", "081234", "Bandung", "github.com", "@example.com", "Universitas Uji", "3,61"} {
		if strings.Contains(string(sent), private) {
			t.Errorf("sent %q to the AI", private)
		}
	}
}

func TestReviewSurvivesAnEdit(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 5)
	svc := NewService(db, &fakeScorer{})
	ctx := context.Background()
	doc, _, err := svc.Create(ctx, f.user, createReq())
	must(t, err)
	_, err = svc.Review(ctx, f.user, doc.ID)
	must(t, err)
	c := doc.Content
	c.Contact.City = "Solo"
	_, err = svc.Update(ctx, f.user, doc.ID, UpdateRequest{Title: "CV", Content: c})
	must(t, err)
	r, err := svc.Quality(ctx, f.user, doc.ID)
	must(t, err)
	if r.ReviewsLeft != MaxReviews-1 || r.ReviewedAt == nil {
		t.Fatalf("%+v", r)
	}
}

func TestQualityHTTP(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 5)
	app := router(NewService(db, &fakeScorer{}), f.user)
	_, body := call(app, http.MethodPost, "/api/v1/cv-documents", createReq())
	path := "/api/v1/cv-documents/" + body["data"].(map[string]any)["id"].(string) + "/score"
	rec, body := call(app, http.MethodGet, path, nil)
	data, _ := body["data"].(map[string]any)
	if rec.Code != http.StatusOK || len(data["criteria"].([]any)) != 7 || data["reviews_left"].(float64) != 3 {
		t.Fatalf("get = %d %v", rec.Code, body)
	}
	if strings.Contains(rec.Body.String(), "internal_score") {
		t.Fatal("the uncalibrated number must stay on the server")
	}
	if rec, body := call(app, http.MethodPost, path, nil); rec.Code != http.StatusOK || body["data"].(map[string]any)["reviews_left"].(float64) != 2 {
		t.Fatalf("post = %d %v", rec.Code, body)
	}
	other := router(NewService(db, &fakeScorer{}), uuid.New())
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if rec, _ := call(other, m, path, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s by another user = %d", m, rec.Code)
		}
	}
}

func TestKeywordsForPosition(t *testing.T) {
	db := testDB(t)
	must(t, db.AutoMigrate(&entity.RiasecCode{}, &entity.ProfessionMainCategory{}, &entity.ProfessionSubCategory{}, &entity.Profession{},
		&entity.ProfessionAlias{}, &entity.Skill{}, &entity.Tool{}, &entity.ProfessionSkill{}, &entity.ProfessionTool{}))
	name := "Penguji Uji " + uuid.NewString()[:8]
	main := entity.ProfessionMainCategory{Name: name, Code: name}
	must(t, db.Create(&main).Error)
	sub := entity.ProfessionSubCategory{MainCategoryID: main.ID, Name: name, Code: name}
	must(t, db.Create(&sub).Error)
	p := entity.Profession{MainCategoryID: main.ID, SubCategoryID: sub.ID, Name: name, Slug: name}
	must(t, db.Create(&p).Error)
	alias := entity.ProfessionAlias{ProfessionID: p.ID, AliasName: "Alias " + name}
	must(t, db.Create(&alias).Error)
	hard, soft := entity.Skill{Name: "Hard " + name}, entity.Skill{Name: "Soft " + name}
	must(t, db.Create(&hard).Error)
	must(t, db.Create(&soft).Error)
	must(t, db.Create(&entity.ProfessionSkill{ProfessionID: p.ID, SkillID: hard.ID, SkillType: "hard", Priority: "wajib"}).Error)
	must(t, db.Create(&entity.ProfessionSkill{ProfessionID: p.ID, SkillID: soft.ID, SkillType: "soft", Priority: "wajib"}).Error)
	t.Cleanup(func() {
		db.Where("profession_id = ?", p.ID).Delete(&entity.ProfessionSkill{})
		db.Delete(&alias)
		db.Delete(&p)
		db.Delete(&hard)
		db.Delete(&soft)
		db.Delete(&sub)
		db.Delete(&main)
	})
	svc := NewService(db, nil)
	for _, position := range []string{strings.ToUpper(name) + " (Intern)", alias.AliasName} {
		k, err := svc.keywords(context.Background(), position)
		must(t, err)
		if k.Profession != name || len(k.Names) != 1 || k.Names[0] != hard.Name {
			t.Fatalf("%s: %+v", position, k)
		}
	}
	if k, err := svc.keywords(context.Background(), "Posisi Yang Tidak Ada"); err != nil || k.Profession != "" {
		t.Fatalf("%+v %v", k, err)
	}
}

func (f *fakeScorer) ReviewActivity(_ context.Context, req AIActivityReviewRequest) (AIScoreResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scores++
	f.lastActivity = req
	if f.scoreErr != nil {
		return AIScoreResponse{}, f.scoreErr
	}
	return AIScoreResponse{Findings: []AIFinding{{ID: "activities", Before: req.Activities, Issue: "Belum jelas.", Suggestion: "Menyusun laporan mingguan."}}}, nil
}
