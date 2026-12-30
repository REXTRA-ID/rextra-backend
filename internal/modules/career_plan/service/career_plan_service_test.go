package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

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
	if err := db.AutoMigrate(&entity.User{}, &entity.CareerPlan{}, &entity.CareerPlanStep{}); err != nil {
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

func validPlan() dto_request.CareerPlanRequest {
	return dto_request.CareerPlanRequest{
		Name: "Budi Utomo", StudyProgram: "Sistem Informasi", Level: "S1",
		GraduationYear: 2026, GoalTerm: "medium",
		CareerFields:    []string{"Teknologi"},
		TargetPositions: []string{" UI/UX Designer ", "UI/UX Designer", "Data Analyst"},
		Skills:          []string{"Figma"},
		Industries:      []string{"Startup"},
	}
}

func status(err error) int {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode
	}
	return 0
}

func TestCareerPlanCreateListGetUpdateDelete(t *testing.T) {
	db := testDB(t)
	svc := NewCareerPlan(db)
	ctx := context.Background()
	user := newUser(t, db)

	created, err := svc.Create(ctx, user, validPlan())
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(created.TargetPositions, ","); got != "UI/UX Designer,Data Analyst" {
		t.Fatalf("target positions = %q", got)
	}

	list, err := svc.List(ctx, user)
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("list = %v, %v", list, err)
	}

	upd := validPlan()
	upd.GoalTerm = "long"
	upd.Skills = []string{"SQL", "Python"}
	updated, err := svc.Update(ctx, user, created.ID, upd)
	if err != nil || updated.GoalTerm != "long" || len(updated.Skills) != 2 {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	got, err := svc.Get(ctx, user, created.ID)
	if err != nil || got.GoalTerm != "long" {
		t.Fatalf("get = %+v, %v", got, err)
	}

	if err := svc.Delete(ctx, user, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, user, created.ID); status(err) != http.StatusNotFound {
		t.Fatalf("get after delete: %v", err)
	}
}

func TestCareerPlanIsPrivateToItsOwner(t *testing.T) {
	db := testDB(t)
	svc := NewCareerPlan(db)
	ctx := context.Background()
	owner, other := newUser(t, db), newUser(t, db)
	plan, err := svc.Create(ctx, owner, validPlan())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, other, plan.ID); status(err) != http.StatusNotFound {
		t.Fatalf("other user get: %v", err)
	}
	if _, err := svc.Update(ctx, other, plan.ID, validPlan()); status(err) != http.StatusNotFound {
		t.Fatalf("other user update: %v", err)
	}
	if err := svc.Delete(ctx, other, plan.ID); status(err) != http.StatusNotFound {
		t.Fatalf("other user delete: %v", err)
	}
	if list, _ := svc.List(ctx, other); len(list) != 0 {
		t.Fatalf("other user sees %d plans", len(list))
	}
	if _, err := svc.Get(ctx, owner, "bukan-uuid"); status(err) != http.StatusNotFound {
		t.Fatalf("bad id: %v", err)
	}
}

func TestCareerPlanRejectsInvalidInput(t *testing.T) {
	db := testDB(t)
	svc := NewCareerPlan(db)
	user := newUser(t, db)
	cases := map[string]func(r *dto_request.CareerPlanRequest){
		"no name":        func(r *dto_request.CareerPlanRequest) { r.Name = "  " },
		"bad level":      func(r *dto_request.CareerPlanRequest) { r.Level = "TK" },
		"bad term":       func(r *dto_request.CareerPlanRequest) { r.GoalTerm = "forever" },
		"bad year":       func(r *dto_request.CareerPlanRequest) { r.GraduationYear = 1800 },
		"no target":      func(r *dto_request.CareerPlanRequest) { r.TargetPositions = []string{" "} },
		"too many items": func(r *dto_request.CareerPlanRequest) { r.Industries = strings.Split("a,b,c,d,e,f,g,h,i,j,k", ",") },
		"item too long":  func(r *dto_request.CareerPlanRequest) { r.Industries = []string{strings.Repeat("x", 61)} },
	}
	for name, mutate := range cases {
		r := validPlan()
		mutate(&r)
		if _, err := svc.Create(context.Background(), user, r); status(err) != http.StatusBadRequest {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
