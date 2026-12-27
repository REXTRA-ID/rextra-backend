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
	"rextra-backend/internal/modules/persona/repository"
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
	if err := db.AutoMigrate(&entity.User{}, &entity.Persona{}); err != nil {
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

func yes(b bool) *bool { return &b }

func request(user string, aspirations []string) dto_request.CreatePersonaRequest {
	return dto_request.CreatePersonaRequest{
		UserID: user, HasCareerGoal: yes(true), BuildingPortofolio: yes(false),
		InRecruitmentProcess: yes(false), CareerAspirations: aspirations,
	}
}

func TestCreateStoresCareerAspirations(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)

	created, err := svc.Create(context.Background(), request(user, []string{"  UI/UX Designer ", "", "Data Analyst"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(created.CareerAspirations, "|"); got != "UI/UX Designer|Data Analyst" {
		t.Fatalf("create response aspirations = %q", got)
	}
	got, err := svc.Get(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got.CareerAspirations, "|") != "UI/UX Designer|Data Analyst" {
		t.Fatalf("get aspirations = %v", got.CareerAspirations)
	}
	if got.PersonaType != string(entity.Builder) {
		t.Fatalf("persona type = %s", got.PersonaType)
	}
}

func TestCreateWithoutAspirationsReturnsEmptyList(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)

	if _, err := svc.Create(context.Background(), request(user, nil)); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.Get(context.Background(), user)
	if got.CareerAspirations == nil || len(got.CareerAspirations) != 0 {
		t.Fatalf("aspirations = %#v, want empty non-nil list", got.CareerAspirations)
	}
}

func TestCreateRejectsInvalidAspirations(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	for name, list := range map[string][]string{
		"more than 3": {"A", "B", "C", "D"},
		"too long":    {strings.Repeat("x", 101)},
	} {
		user := newUser(t, db)
		_, err := svc.Create(context.Background(), request(user, list))
		var my myerror.Error
		if !errors.As(err, &my) || my.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: err = %v, want 400", name, err)
		}
		if _, found, _ := repository.NewPersona(db).GetByUserID(context.Background(), nil, user); found {
			t.Fatalf("%s: persona was saved", name)
		}
	}
}
