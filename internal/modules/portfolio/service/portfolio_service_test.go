package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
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
	if err := db.AutoMigrate(&entity.User{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{}); err != nil {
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

func status(err error) int {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode
	}
	return 0
}

func activity() dto_request.PortfolioActivityRequest {
	return dto_request.PortfolioActivityRequest{
		Name: " Program Bangkit 2024 Batch 1 ", Category: "Studi Independen",
		IsFinished: true, StartDate: "2024-01-10", EndDate: "2024-04-16",
		Role: "Mobile Development Cohort", Activities: "Membangun aplikasi Android",
		Outcomes: "Lulus dengan capstone",
	}
}

func TestPortfolioSemesterAndActivityFlow(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)

	sem, err := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 3, Status: "ongoing"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 3, Status: "completed"}); status(err) != http.StatusConflict {
		t.Fatalf("duplicate semester: %v", err)
	}
	if _, err := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 1, Status: "completed"}); err != nil {
		t.Fatal(err)
	}

	act, err := svc.CreateActivity(ctx, user, sem.ID, activity())
	if err != nil {
		t.Fatal(err)
	}
	if act.Name != "Program Bangkit 2024 Batch 1" || act.EndDate == nil || *act.EndDate != "2024-04-16" {
		t.Fatalf("activity = %+v", act)
	}

	list, err := svc.ListSemesters(ctx, user)
	if err != nil || len(list) != 2 || list[0].Semester != 1 || list[1].ActivityCount != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}

	detail, err := svc.GetSemester(ctx, user, sem.ID)
	if err != nil || len(detail.Activities) != 1 || detail.Status != "ongoing" {
		t.Fatalf("detail = %+v, %v", detail, err)
	}

	upd := activity()
	upd.IsFinished = false
	upd.EndDate = ""
	got, err := svc.UpdateActivity(ctx, user, act.ID, upd)
	if err != nil || got.IsFinished || got.EndDate != nil {
		t.Fatalf("update = %+v, %v", got, err)
	}

	if _, err := svc.UpdateSemester(ctx, user, sem.ID, dto_request.PortfolioSemesterRequest{Semester: 3, Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSemester(ctx, user, sem.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetActivity(ctx, user, act.ID); status(err) != http.StatusNotFound {
		t.Fatalf("activity should go with its semester: %v", err)
	}
}

func TestPortfolioIsPrivateToItsOwner(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	owner, other := newUser(t, db), newUser(t, db)
	sem, _ := svc.CreateSemester(ctx, owner, dto_request.PortfolioSemesterRequest{Semester: 2, Status: "planned"})
	act, err := svc.CreateActivity(ctx, owner, sem.ID, activity())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetSemester(ctx, other, sem.ID); status(err) != http.StatusNotFound {
		t.Fatalf("other get semester: %v", err)
	}
	if _, err := svc.CreateActivity(ctx, other, sem.ID, activity()); status(err) != http.StatusNotFound {
		t.Fatalf("other add activity: %v", err)
	}
	if _, err := svc.UpdateActivity(ctx, other, act.ID, activity()); status(err) != http.StatusNotFound {
		t.Fatalf("other update activity: %v", err)
	}
	if err := svc.DeleteActivity(ctx, other, act.ID); status(err) != http.StatusNotFound {
		t.Fatalf("other delete activity: %v", err)
	}
	if list, _ := svc.ListSemesters(ctx, other); len(list) != 0 {
		t.Fatalf("other sees %d semesters", len(list))
	}
}

func TestPortfolioRejectsInvalidInput(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)
	for name, r := range map[string]dto_request.PortfolioSemesterRequest{
		"semester 0":  {Semester: 0, Status: "ongoing"},
		"semester 15": {Semester: 15, Status: "ongoing"},
		"bad status":  {Semester: 4, Status: "done"},
	} {
		if _, err := svc.CreateSemester(ctx, user, r); status(err) != http.StatusBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
	sem, _ := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 5, Status: "ongoing"})
	cases := map[string]func(r *dto_request.PortfolioActivityRequest){
		"no name":          func(r *dto_request.PortfolioActivityRequest) { r.Name = " " },
		"bad category":     func(r *dto_request.PortfolioActivityRequest) { r.Category = "Main Game" },
		"no role":          func(r *dto_request.PortfolioActivityRequest) { r.Role = "" },
		"bad start":        func(r *dto_request.PortfolioActivityRequest) { r.StartDate = "10-01-2024" },
		"finished no end":  func(r *dto_request.PortfolioActivityRequest) { r.EndDate = "" },
		"end before start": func(r *dto_request.PortfolioActivityRequest) { r.EndDate = "2023-12-31" },
		"long outcomes":    func(r *dto_request.PortfolioActivityRequest) { r.Outcomes = strings.Repeat("a", 1001) },
		"finished but ends in the future": func(r *dto_request.PortfolioActivityRequest) {
			r.StartDate, r.EndDate = "2026-03-05", "2999-02-27"
		},
	}
	for name, mutate := range cases {
		r := activity()
		mutate(&r)
		if _, err := svc.CreateActivity(ctx, user, sem.ID, r); status(err) != http.StatusBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A finished activity may end today or earlier; one that ends later is
// still running and must be saved as not finished.
func TestPortfolioFinishedEndDate(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)
	sem, err := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 5, Status: "ongoing"})
	if err != nil {
		t.Fatal(err)
	}

	today := time.Now().In(latestIndonesianZone).Format("2006-01-02")
	r := activity()
	r.StartDate, r.EndDate = "2026-01-01", today
	if _, err := svc.CreateActivity(ctx, user, sem.ID, r); err != nil {
		t.Errorf("finished today: %v", err)
	}

	r = activity()
	r.IsFinished = false
	r.StartDate, r.EndDate = "2026-03-05", "2999-02-27"
	got, err := svc.CreateActivity(ctx, user, sem.ID, r)
	if err != nil || got.IsFinished {
		t.Errorf("ongoing with future end: %+v %v", got, err)
	}
}

func TestPortfolioActivityCVFieldsAreOptional(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)
	sem, _ := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 4, Status: "ongoing"})

	plain, err := svc.CreateActivity(ctx, user, sem.ID, activity())
	if err != nil || plain.Organization != "" || plain.Location != "" || plain.ProofLink != "" {
		t.Fatalf("without cv fields = %+v, %v", plain, err)
	}

	req := activity()
	req.Organization = ptr(" Dicoding Indonesia ")
	req.Location = ptr(" Bandung ")
	req.ProofLink = ptr("dicoding.com/certificates/ABC123")
	got, err := svc.CreateActivity(ctx, user, sem.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if got.Organization != "Dicoding Indonesia" || got.Location != "Bandung" || got.ProofLink != "https://dicoding.com/certificates/ABC123" {
		t.Fatalf("cv fields = %+v", got)
	}
	again, _ := svc.GetActivity(ctx, user, got.ID)
	if again.Organization != "Dicoding Indonesia" || again.ProofLink != "https://dicoding.com/certificates/ABC123" {
		t.Fatalf("stored cv fields = %+v", again)
	}
}

func TestPortfolioActivityRejectsBadProofLink(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)
	sem, _ := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 5, Status: "ongoing"})
	for _, link := range []string{"bukan tautan", "ftp://files.example.com/a", "https://", "javascript:alert(1)"} {
		req := activity()
		req.ProofLink = ptr(link)
		_, err := svc.CreateActivity(ctx, user, sem.ID, req)
		if status(err) != http.StatusBadRequest || !strings.Contains(detail(err), "proof_link") {
			t.Fatalf("%q: %v", link, err)
		}
	}
	long := activity()
	long.Organization = ptr(strings.Repeat("a", 151))
	if _, err := svc.CreateActivity(ctx, user, sem.ID, long); status(err) != http.StatusBadRequest || !strings.Contains(detail(err), "organization") {
		t.Fatalf("long organization: %v", err)
	}
}

func detail(err error) string {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.Detail
	}
	return ""
}

func ptr(s string) *string { return &s }

// An older app sends no CV fields when it edits an activity; the stored
// values must survive. An empty string clears a field on purpose.
func TestPortfolioUpdateKeepsCVFieldsTheClientDidNotSend(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)
	sem, _ := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 7, Status: "ongoing"})
	req := activity()
	req.Organization, req.Location, req.ProofLink = ptr("PT A"), ptr("Bandung"), ptr("https://a.id/x")
	act, err := svc.CreateActivity(ctx, user, sem.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.UpdateActivity(ctx, user, act.ID, activity())
	if err != nil || got.Organization != "PT A" || got.Location != "Bandung" || got.ProofLink != "https://a.id/x" {
		t.Fatalf("fields not sent were lost: %+v, %v", got, err)
	}
	clear := activity()
	clear.Organization, clear.ProofLink = ptr(""), ptr("")
	got, err = svc.UpdateActivity(ctx, user, act.ID, clear)
	if err != nil || got.Organization != "" || got.ProofLink != "" || got.Location != "Bandung" {
		t.Fatalf("clearing = %+v, %v", got, err)
	}
}

// A review that finishes between reading and saving the form must survive.
func TestPortfolioUpdateDoesNotTouchTheAIReview(t *testing.T) {
	db := testDB(t)
	svc := NewPortfolio(db)
	ctx := context.Background()
	user := newUser(t, db)
	sem, err := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 3, Status: "ongoing"})
	if err != nil {
		t.Fatal(err)
	}
	act, err := svc.CreateActivity(ctx, user, sem.ID, activity())
	if err != nil {
		t.Fatal(err)
	}
	other := testDB(t)
	raced := false
	if err := db.Callback().Update().Before("gorm:update").Register("race", func(*gorm.DB) {
		if !raced {
			raced = true
			other.Exec(`UPDATE portfolio_activities SET reviews_used = 2, review = '{"known":["x"]}' WHERE id = ?`, act.ID)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateActivity(ctx, user, act.ID, activity()); err != nil {
		t.Fatal(err)
	}
	var got entity.PortfolioActivity
	if err := other.First(&got, "id = ?", act.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !raced || got.ReviewsUsed != 2 || got.Review == nil {
		t.Fatalf("raced %v, used %d, review %v", raced, got.ReviewsUsed, got.Review)
	}
}

func TestActivitySkillTags(t *testing.T) {
	db := testDB(t)
	svc, ctx, user := NewPortfolio(db), context.Background(), newUser(t, db)
	sem, err := svc.CreateSemester(ctx, user, dto_request.PortfolioSemesterRequest{Semester: 1, Status: "ongoing"})
	if err != nil {
		t.Fatal(err)
	}
	req := activity()
	a, err := svc.CreateActivity(ctx, user, sem.ID, req)
	if err != nil || a.Skills == nil || len(a.Skills) != 0 {
		t.Fatalf("no tags = %v, %v", a.Skills, err)
	}
	req.Skills = &[]string{" Golang ", "golang", "", "Redis"}
	if a, err = svc.UpdateActivity(ctx, user, a.ID, req); err != nil || strings.Join(a.Skills, ",") != "Golang,Redis" {
		t.Fatalf("tags = %v, %v", a.Skills, err)
	}
	req.Skills = nil // an older app does not send them
	if a, err = svc.UpdateActivity(ctx, user, a.ID, req); err != nil || len(a.Skills) != 2 {
		t.Fatalf("kept = %v, %v", a.Skills, err)
	}
	many := strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",")
	req.Skills = &many
	if _, err = svc.UpdateActivity(ctx, user, a.ID, req); status(err) != http.StatusBadRequest {
		t.Fatalf("too many: %v", err)
	}
}
