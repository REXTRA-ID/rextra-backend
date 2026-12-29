package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	portfolioSvc "rextra-backend/internal/modules/portfolio/service"
	myerror "rextra-backend/internal/pkg/error"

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
	if err := db.AutoMigrate(&entity.User{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{},
		&entity.ExplorationActivity{}, &entity.ExplorationStage{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newUser(t *testing.T, db *gorm.DB) string {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID.String()
}

func code(err error) int {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode
	}
	return 0
}

func internship() dto_request.ExplorationActivityRequest {
	return dto_request.ExplorationActivityRequest{
		Name: " Magang Data Analyst ", Type: "Magang/KP", Organizer: "PT Contoh", HasSelection: true,
		Status: "planned", StartDate: "2027-02-01", EndDate: "2027-07-31", Link: "https://example.com/magang",
	}
}

func TestTypesFollowTheRFS(t *testing.T) {
	types := New(nil).Types()
	if len(types) != 11 {
		t.Fatalf("%d types, want the 11 of the RFS", len(types))
	}
	byName := map[string]bool{}
	for _, ty := range types {
		byName[ty.Name] = ty.HasSelection
		if ty.Name == "Kompetisi" && (ty.PortfolioCategory == nil || *ty.PortfolioCategory != "Lomba") {
			t.Errorf("Kompetisi goes to portfolio as %v, want Lomba", ty.PortfolioCategory)
		}
		if ty.PortfolioCategory != nil {
			ok := false
			for _, c := range portfolioSvc.ActivityCategories {
				ok = ok || c == *ty.PortfolioCategory
			}
			if !ok {
				t.Errorf("%s maps to unknown portfolio category %q", ty.Name, *ty.PortfolioCategory)
			}
		}
	}
	for name, sel := range map[string]bool{"Magang/KP": true, "Program Fresh Graduate": true, "Kompetisi": true, "Kursus": false, "Bootcamp": false} {
		if got, ok := byName[name]; !ok || got != sel {
			t.Errorf("%s: present %v, selection %v, want %v", name, ok, got, sel)
		}
	}
}

func TestSelectionGetsTheSuggestedStages(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)

	a, err := svc.Create(ctx, user, internship())
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Magang Data Analyst" || a.Status != "planned" || a.StartDate == nil || *a.StartDate != "2027-02-01" {
		t.Errorf("activity = %+v", a)
	}
	want := []string{"Pendaftaran", "Seleksi berkas", "Tes", "Wawancara", "Pengumuman"}
	if len(a.Stages) != len(want) {
		t.Fatalf("stages = %+v, want %v", a.Stages, want)
	}
	for i, s := range a.Stages {
		if s.Name != want[i] || s.Status != "waiting" || s.Date != nil {
			t.Errorf("stage %d = %+v, want %s waiting without date", i, s, want[i])
		}
	}
	course := dto_request.ExplorationActivityRequest{Name: "Kursus SQL", Type: "Kursus", Status: "ongoing"}
	if c, err := svc.Create(ctx, user, course); err != nil || len(c.Stages) != 0 {
		t.Errorf("course stages = %+v (%v), want none", c.Stages, err)
	}
	// Stages the user gives replace the suggestion, even none.
	req := internship()
	req.Stages = &[]dto_request.ExplorationStageRequest{}
	if c, err := svc.Create(ctx, user, req); err != nil || len(c.Stages) != 0 {
		t.Errorf("given no stages = %+v (%v)", c.Stages, err)
	}
}

func TestUpdateReplacesTheStages(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)
	a, err := svc.Create(ctx, user, internship())
	if err != nil {
		t.Fatal(err)
	}
	req := internship()
	req.Status = "ongoing"
	req.Stages = &[]dto_request.ExplorationStageRequest{
		{Name: "Pendaftaran", Date: "2027-01-05", Status: "passed"},
		{Name: " Tes coding ", Date: "2027-01-20", Status: "waiting"},
	}
	u, err := svc.Update(ctx, user, a.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if u.Status != "ongoing" || len(u.Stages) != 2 || u.Stages[1].Name != "Tes coding" || u.Stages[0].Status != "passed" ||
		u.Stages[1].Date == nil || *u.Stages[1].Date != "2027-01-20" {
		t.Fatalf("updated = %+v", u)
	}
	var n int64
	db.Model(&entity.ExplorationStage{}).Where("activity_id = ?", a.ID).Count(&n)
	if n != 2 {
		t.Errorf("%d stage rows, want 2", n)
	}
	// Leaving stages out of an update keeps them.
	req.Stages = nil
	req.Notes = "Siapkan portofolio"
	if u, err := svc.Update(ctx, user, a.ID, req); err != nil || len(u.Stages) != 2 || u.Notes != "Siapkan portofolio" {
		t.Errorf("update without stages = %+v (%v)", u, err)
	}
}

func TestInvalidActivitiesAreRefused(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	user := newUser(t, db)
	eleven := make([]dto_request.ExplorationStageRequest, 11)
	for i := range eleven {
		eleven[i] = dto_request.ExplorationStageRequest{Name: "Tahap", Status: "waiting"}
	}
	for name, change := range map[string]func(*dto_request.ExplorationActivityRequest){
		"no name":          func(r *dto_request.ExplorationActivityRequest) { r.Name = "  " },
		"unknown type":     func(r *dto_request.ExplorationActivityRequest) { r.Type = "Liburan" },
		"unknown status":   func(r *dto_request.ExplorationActivityRequest) { r.Status = "maybe" },
		"end before start": func(r *dto_request.ExplorationActivityRequest) { r.EndDate = "2027-01-01" },
		"bad date":         func(r *dto_request.ExplorationActivityRequest) { r.StartDate = "01-02-2027" },
		"not a web link":   func(r *dto_request.ExplorationActivityRequest) { r.Link = "javascript:alert(1)" },
		"stage status": func(r *dto_request.ExplorationActivityRequest) {
			r.Stages = &[]dto_request.ExplorationStageRequest{{Name: "Tes", Status: "lulus"}}
		},
		"stage name": func(r *dto_request.ExplorationActivityRequest) {
			r.Stages = &[]dto_request.ExplorationStageRequest{{Status: "waiting"}}
		},
		"too many stages": func(r *dto_request.ExplorationActivityRequest) { r.Stages = &eleven },
	} {
		req := internship()
		change(&req)
		if _, err := svc.Create(context.Background(), user, req); code(err) != http.StatusBadRequest {
			t.Errorf("%s: err = %v, want 400", name, err)
		}
	}
}

func TestActivitiesBelongToTheirUser(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	owner, other := newUser(t, db), newUser(t, db)
	a, err := svc.Create(ctx, owner, internship())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, other, a.ID); code(err) != http.StatusNotFound {
		t.Errorf("get by another user: %v", err)
	}
	if _, err := svc.Update(ctx, other, a.ID, internship()); code(err) != http.StatusNotFound {
		t.Errorf("update by another user: %v", err)
	}
	if err := svc.Delete(ctx, other, a.ID); code(err) != http.StatusNotFound {
		t.Errorf("delete by another user: %v", err)
	}
	if list, err := svc.List(ctx, other); err != nil || len(list) != 0 {
		t.Errorf("another user's list = %+v (%v)", list, err)
	}
	if _, err := svc.Get(ctx, owner, "not-a-uuid"); code(err) != http.StatusNotFound {
		t.Errorf("bad id: %v", err)
	}
	b, _ := svc.Create(ctx, owner, dto_request.ExplorationActivityRequest{Name: "Kursus SQL", Type: "Kursus", Status: "ongoing"})
	if list, err := svc.List(ctx, owner); err != nil || len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("list = %+v (%v), want the newest first", list, err)
	}
	if err := svc.Delete(ctx, owner, a.ID); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Model(&entity.ExplorationStage{}).Where("activity_id = ?", a.ID).Count(&n)
	if n != 0 {
		t.Errorf("%d stages left after delete", n)
	}
}

func TestFinishedActivityIsSavedToThePortfolioOnce(t *testing.T) {
	db := testDB(t)
	port := portfolioSvc.NewPortfolio(db)
	svc := New(db)
	ctx := context.Background()
	user, other := newUser(t, db), newUser(t, db)
	sem, err := port.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 5, Status: "ongoing"})
	if err != nil {
		t.Fatal(err)
	}
	req := internship()
	req.StartDate, req.EndDate = "2026-02-01", "2026-07-31"
	a, err := svc.Create(ctx, user, req)
	if err != nil {
		t.Fatal(err)
	}
	entry := dto_request.ExplorationToPortfolioRequest{SemesterID: sem.ID, PortfolioActivityRequest: dto_request.PortfolioActivityRequest{
		Name: "Magang Data Analyst", Category: "Magang", IsFinished: true, StartDate: "2026-02-01", EndDate: "2026-07-31", Role: "Data Analyst Intern",
	}}
	if _, err := svc.SaveToPortfolio(ctx, user, a.ID, entry); code(err) != http.StatusBadRequest {
		t.Errorf("unfinished activity saved: %v", err)
	}
	req.Status = "done"
	if _, err := svc.Update(ctx, user, a.ID, req); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveToPortfolio(ctx, other, a.ID, entry); code(err) != http.StatusNotFound {
		t.Errorf("another user saved it: %v", err)
	}
	p, err := svc.SaveToPortfolio(ctx, user, a.ID, entry)
	if err != nil {
		t.Fatal(err)
	}
	if p.SemesterID != sem.ID || p.Role != "Data Analyst Intern" || p.Category != "Magang" {
		t.Errorf("portfolio entry = %+v", p)
	}
	got, _ := svc.Get(ctx, user, a.ID)
	if got.PortfolioActivityID == nil || *got.PortfolioActivityID != p.ID {
		t.Errorf("activity links %v, want %s", got.PortfolioActivityID, p.ID)
	}
	if _, err := svc.SaveToPortfolio(ctx, user, a.ID, entry); code(err) != http.StatusConflict {
		t.Errorf("saved twice: %v", err)
	}
	// Removing the portfolio entry frees the activity to be saved again.
	if err := port.DeleteActivity(ctx, user, p.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Get(ctx, user, a.ID); got.PortfolioActivityID != nil {
		t.Errorf("link kept after the entry was deleted: %v", *got.PortfolioActivityID)
	}
	if _, err := svc.SaveToPortfolio(ctx, user, a.ID, entry); err != nil {
		t.Errorf("saving again after delete: %v", err)
	}
}

// The CV needs the organizer: a portfolio entry saved from Eksplorasi takes
// it from the activity when the client sends none, keeps what the user
// typed, and stays empty when the user cleared it. The Eksplorasi link may
// be a registration page, so it is never used as proof.
func TestPortfolioEntryFromExplorationKeepsOrganizer(t *testing.T) {
	db := testDB(t)
	port := portfolioSvc.NewPortfolio(db)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)
	sem, _ := port.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 6, Status: "ongoing"})
	base := dto_request.PortfolioActivityRequest{
		Name: "Magang Data Analyst", Category: "Magang", IsFinished: true, StartDate: "2026-02-01", EndDate: "2026-07-31", Role: "Data Analyst Intern",
	}
	save := func(entry dto_request.PortfolioActivityRequest) dto_response.PortfolioActivity {
		t.Helper()
		req := internship()
		req.StartDate, req.EndDate, req.Status = "2026-02-01", "2026-07-31", "done"
		a, err := svc.Create(ctx, user, req)
		if err != nil {
			t.Fatal(err)
		}
		p, err := svc.SaveToPortfolio(ctx, user, a.ID, dto_request.ExplorationToPortfolioRequest{SemesterID: sem.ID, PortfolioActivityRequest: entry})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	str := func(s string) *string { return &s }

	if p := save(base); p.Organization != "PT Contoh" || p.ProofLink != "" {
		t.Errorf("not sent = %q %q", p.Organization, p.ProofLink)
	}
	typed := base
	typed.Organization, typed.ProofLink = str("PT Lain"), str("https://contoh.id/sertifikat")
	if p := save(typed); p.Organization != "PT Lain" || p.ProofLink != "https://contoh.id/sertifikat" {
		t.Errorf("typed = %q %q", p.Organization, p.ProofLink)
	}
	cleared := base
	cleared.Organization = str("")
	if p := save(cleared); p.Organization != "" {
		t.Errorf("cleared organizer came back: %q", p.Organization)
	}
}
