package cv

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.User{}, &entity.Persona{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{},
		&entity.UserLink{}, &entity.TokenWallet{}, &entity.TokenLedger{}, &entity.TokenGrant{}, &entity.CVDocument{}, &entity.CVJobCheck{}, &entity.UserPhoto{}, &entity.ProfilePhoto{}); err != nil {
		t.Fatal(err)
	}
	must(t, migrations.AddPhotoDeletions(db))
	return db
}

// adult is old enough for the AI features.
var adult = time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC)

type fixture struct {
	db   *gorm.DB
	user uuid.UUID
}

// newAchiever makes a user with an Achiever persona, n activities and a wallet.
func newAchiever(t *testing.T, db *gorm.DB, activities int, balance int64) fixture {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Sari Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "081234", Role: entity.RoleUser, BirthDate: &adult, AIConsentAt: &adult}
	must(t, db.Create(&u).Error)
	must(t, db.Create(&entity.Persona{UserID: u.ID, PersonaType: entity.Achiever}).Error)
	sem := entity.PortfolioSemester{UserID: u.ID, Semester: 5, Status: "ongoing"}
	must(t, db.Create(&sem).Error)
	cats := []string{"Magang", "Proyek", "Organisasi Intra Kampus", "Sertifikasi", "Lomba", "Studi Independen"}
	for i := 0; i < activities; i++ {
		must(t, db.Create(&entity.PortfolioActivity{
			SemesterID: sem.ID, UserID: u.ID, Name: "Kegiatan " + string(rune('A'+i)), Category: cats[i%len(cats)],
			StartDate: time.Date(2024, time.Month(1+i%12), 1, 0, 0, 0, 0, time.UTC), Role: "Anggota",
			Activities: "Mengolah data", Outcomes: "Laporan dipakai 3 tim", Organization: "Org " + string(rune('A'+i)),
		}).Error)
	}
	must(t, db.Create(&entity.UserLink{UserID: u.ID, Platform: "github", URL: "https://github.com/sari", Position: 0}).Error)
	must(t, db.Create(&entity.TokenWallet{UserID: u.ID, Balance: balance}).Error)
	return fixture{db: db, user: u.ID}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type fakeAI struct {
	mu     sync.Mutex
	calls  int
	err    error
	during func()
	delay  time.Duration
}

func (f *fakeAI) Draft(_ context.Context, req AIDraftRequest) (AIDraftResponse, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	if f.during != nil {
		f.during()
	}
	if f.err != nil {
		return AIDraftResponse{}, f.err
	}
	out := AIDraftResponse{Summary: "Ringkasan dari AI."}
	for i, a := range req.Activities {
		out.Items = append(out.Items, AIDraftItem{ID: a.ID, Relevant: i%2 == 0, Bullets: []string{"Mengolah data " + a.Name}})
	}
	out.Questions = []AIQuestion{{ID: req.Activities[0].ID, Question: "Berapa peserta?"}}
	return out, nil
}

func createReq() CreateRequest {
	return CreateRequest{
		RequestID: uuid.NewString(), Language: "id", TargetPosition: "Data Analyst", City: "Bandung",
		Education: []entity.CVEducation{{Level: "S1", Institution: "Universitas Uji", Program: "Statistika", Start: "2022-08", End: "2026-07", Ongoing: true, GPA: "3,61"}},
		Skills:    entity.CVSkills{Hard: []string{"SQL"}, Tools: []string{"Python"}},
		Languages: []entity.CVSpokenLanguage{{Name: "Bahasa Indonesia", Level: "Penutur asli"}},
	}
}

func balance(t *testing.T, db *gorm.DB, user uuid.UUID) int64 {
	t.Helper()
	var w entity.TokenWallet
	must(t, db.Where("user_id = ?", user).First(&w).Error)
	return w.Balance
}

func countRows(t *testing.T, db *gorm.DB, model any, where string, args ...any) int64 {
	t.Helper()
	var n int64
	must(t, db.Model(model).Where(where, args...).Count(&n).Error)
	return n
}

func failureOf(err error) Failure {
	var f Failure
	errors.As(err, &f)
	return f
}

func TestCreateChargesFiveTokensAndBuildsTheDraft(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 4, 12)
	doc, created, err := NewService(db, &fakeAI{}).Create(context.Background(), f.user, createReq())
	if err != nil || !created {
		t.Fatalf("create: %v %v", created, err)
	}
	if got := balance(t, db, f.user); got != 7 {
		t.Fatalf("balance = %d, want 7", got)
	}
	var ledger entity.TokenLedger
	must(t, db.Where("reference_id = ?", doc.ID).First(&ledger).Error)
	if ledger.Direction != entity.DirectionOUT || ledger.SourceType != entity.SourceTypeUsage || ledger.Amount != 5 ||
		ledger.BalanceBefore != 12 || ledger.BalanceAfter != 7 || ledger.Metadata["feature"] != "CV_GENERATOR" {
		t.Fatalf("ledger = %+v", ledger)
	}
	c := doc.Content
	if c.Contact.Name != "Sari Uji" || c.Contact.Phone != "081234" || c.Contact.City != "Bandung" {
		t.Fatalf("contact = %+v", c.Contact)
	}
	if len(c.Links) != 1 || c.Links[0].Label != "GitHub" {
		t.Fatalf("links = %+v", c.Links)
	}
	if c.Summary.Text != "Ringkasan dari AI." || len(c.Items) != 4 || len(c.Questions) != 1 {
		t.Fatalf("content = %+v", c)
	}
	first := c.Items[0] // newest first
	if first.Name != "Kegiatan D" || first.Section != "certification" || first.Bullets[0] != "Mengolah data Kegiatan D" || !first.Included {
		t.Fatalf("first item = %+v", first)
	}
	if first.Original != "Mengolah data\nLaporan dipakai 3 tim" {
		t.Fatalf("original = %q", first.Original)
	}
	var p entity.Persona
	must(t, db.Where("user_id = ?", f.user).First(&p).Error)
	if !p.CVCreated {
		t.Fatal("cv_created mission not marked")
	}
}

func TestAIFailureLeavesTheBalanceAlone(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 10)
	_, _, err := NewService(db, &fakeAI{err: errors.New("down")}).Create(context.Background(), f.user, createReq())
	if fl := failureOf(err); fl.Status != 503 || fl.Code != "cv_ai_unavailable" {
		t.Fatalf("err = %v", err)
	}
	if balance(t, db, f.user) != 10 || countRows(t, db, &entity.CVDocument{}, "user_id = ?", f.user) != 0 {
		t.Fatal("balance or drafts changed")
	}
}

func TestNotEnoughTokensIsRefusedBeforeCallingAI(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 4)
	ai := &fakeAI{}
	_, _, err := NewService(db, ai).Create(context.Background(), f.user, createReq())
	fl := failureOf(err)
	if fl.Status != 402 || fl.Code != "insufficient_tokens" || ai.calls != 0 {
		t.Fatalf("err = %+v calls=%d", fl, ai.calls)
	}
	if data, ok := fl.Data.(map[string]any); !ok || data["balance"] != int64(4) || data["required"] != int64(5) {
		t.Fatalf("data = %#v", fl.Data)
	}
}

func TestBalanceSpentDuringGenerationIsRefusedWithoutDraft(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 6)
	ai := &fakeAI{during: func() {
		db.Model(&entity.TokenWallet{}).Where("user_id = ?", f.user).Update("balance", 2)
	}}
	_, _, err := NewService(db, ai).Create(context.Background(), f.user, createReq())
	if failureOf(err).Status != 402 {
		t.Fatalf("err = %v", err)
	}
	if balance(t, db, f.user) != 2 || countRows(t, db, &entity.CVDocument{}, "user_id = ?", f.user) != 0 {
		t.Fatal("charged or saved after the balance ran out")
	}
}

func TestSameRequestIDIsChargedOnce(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 20)
	svc := NewService(db, &fakeAI{})
	req := createReq()
	first, created1, err1 := svc.Create(context.Background(), f.user, req)
	again, created2, err2 := svc.Create(context.Background(), f.user, req)
	if err1 != nil || err2 != nil || !created1 || created2 || first.ID != again.ID {
		t.Fatalf("first=%v/%v again=%v/%v", created1, err1, created2, err2)
	}
	if balance(t, db, f.user) != 15 {
		t.Fatalf("balance = %d", balance(t, db, f.user))
	}
}

func TestConcurrentSameRequestIsChargedOnce(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 20)
	svc := NewService(db, &fakeAI{delay: 50 * time.Millisecond})
	req := createReq()
	var wg sync.WaitGroup
	ids := make([]uuid.UUID, 3)
	errs := make([]error, 3)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			doc, _, err := svc.Create(context.Background(), f.user, req)
			errs[i] = err
			if doc != nil {
				ids[i] = doc.ID
			}
		}(i)
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil || ids[i] != ids[0] {
			t.Fatalf("results = %v %v", ids, errs)
		}
	}
	if balance(t, db, f.user) != 15 || countRows(t, db, &entity.CVDocument{}, "user_id = ?", f.user) != 1 {
		t.Fatalf("balance = %d", balance(t, db, f.user))
	}
}

func TestOnlyAchieversCanCreate(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 5, 20)
	must(t, db.Model(&entity.Persona{}).Where("user_id = ?", f.user).Update("persona_type", entity.Builder).Error)
	ai := &fakeAI{}
	_, _, err := NewService(db, ai).Create(context.Background(), f.user, createReq())
	if fl := failureOf(err); fl.Status != 403 || fl.Code != "achiever_required" || ai.calls != 0 {
		t.Fatalf("err = %+v", fl)
	}
}

func TestMinimumDataIsRequired(t *testing.T) {
	db := testDB(t)
	cases := []struct {
		name       string
		activities int
		edit       func(*CreateRequest)
		code       string
	}{
		{"two activities", 2, func(*CreateRequest) {}, "activities_required"},
		{"no education", 3, func(r *CreateRequest) { r.Education = nil }, "education_required"},
		{"no target", 3, func(r *CreateRequest) { r.TargetPosition = "  " }, "invalid_request"},
		{"bad language", 3, func(r *CreateRequest) { r.Language = "fr" }, "invalid_request"},
		{"bad request id", 3, func(r *CreateRequest) { r.RequestID = "x" }, "invalid_request"},
		{"bad month", 3, func(r *CreateRequest) { r.Education[0].Start = "2022-13" }, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAchiever(t, db, tc.activities, 20)
			req := createReq()
			tc.edit(&req)
			ai := &fakeAI{}
			_, _, err := NewService(db, ai).Create(context.Background(), f.user, req)
			if fl := failureOf(err); fl.Code != tc.code || ai.calls != 0 || balance(t, db, f.user) != 20 {
				t.Fatalf("err = %+v calls=%d", fl, ai.calls)
			}
		})
	}
}

func TestDraftsArePrivateToTheirOwner(t *testing.T) {
	db := testDB(t)
	owner := newAchiever(t, db, 3, 20)
	other := newAchiever(t, db, 3, 20)
	svc := NewService(db, &fakeAI{})
	doc, _, err := svc.Create(context.Background(), owner.user, createReq())
	must(t, err)
	if _, err := svc.Get(context.Background(), other.user, doc.ID); failureOf(err).Status != 404 {
		t.Fatalf("get: %v", err)
	}
	if _, err := svc.Update(context.Background(), other.user, doc.ID, UpdateRequest{Title: "x", Content: doc.Content}); failureOf(err).Status != 404 {
		t.Fatalf("update: %v", err)
	}
	if err := svc.Delete(context.Background(), other.user, doc.ID); failureOf(err).Status != 404 {
		t.Fatalf("delete: %v", err)
	}
	if list, _ := svc.List(context.Background(), other.user); len(list) != 0 {
		t.Fatalf("list = %v", list)
	}
	if list, _ := svc.List(context.Background(), owner.user); len(list) != 1 || list[0].ID != doc.ID {
		t.Fatalf("owner list = %v", list)
	}
}

func TestUpdateSavesEditsAndChecksLimits(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 20)
	svc := NewService(db, &fakeAI{})
	doc, _, err := svc.Create(context.Background(), f.user, createReq())
	must(t, err)

	c := doc.Content
	c.Summary.Text = "Ringkasan yang saya tulis sendiri."
	c.Items[0].Bullets = []string{"Poin baru"}
	c.Items[1].Included = false
	saved, err := svc.Update(context.Background(), f.user, doc.ID, UpdateRequest{Title: "CV untuk Bank", Content: c})
	must(t, err)
	again, err := svc.Get(context.Background(), f.user, doc.ID)
	must(t, err)
	if saved.Title != "CV untuk Bank" || again.Content.Summary.Text != c.Summary.Text || again.Content.Items[0].Bullets[0] != "Poin baru" || again.Content.Items[1].Included {
		t.Fatalf("saved = %+v", again.Content)
	}

	bad := []func(*entity.CVContent){
		func(c *entity.CVContent) { c.Items[0].Bullets = make([]string, 9) },
		func(c *entity.CVContent) { c.Summary.Text = string(make([]byte, 1300)) },
		func(c *entity.CVContent) { c.Links = append(c.Links, c.Links[0], c.Links[0], c.Links[0], c.Links[0]) },
		func(c *entity.CVContent) { c.Links[0].URL = "javascript:alert(1)" },
		func(c *entity.CVContent) { c.Items[0].ActivityID = uuid.NewString() },
	}
	for i, edit := range bad {
		c := again.Content
		c.Items = append([]entity.CVItem(nil), again.Content.Items...)
		c.Links = append([]entity.CVLink(nil), again.Content.Links...)
		edit(&c)
		if _, err := svc.Update(context.Background(), f.user, doc.ID, UpdateRequest{Title: "x", Content: c}); failureOf(err).Code != "invalid_request" {
			t.Fatalf("case %d: err = %v", i, err)
		}
	}
}

func TestDeleteRemovesTheDraft(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 3, 20)
	svc := NewService(db, &fakeAI{})
	doc, _, err := svc.Create(context.Background(), f.user, createReq())
	must(t, err)
	must(t, svc.Delete(context.Background(), f.user, doc.ID))
	if _, err := svc.Get(context.Background(), f.user, doc.ID); failureOf(err).Status != 404 {
		t.Fatalf("get after delete: %v", err)
	}
}
