package service

import (
	"context"
	"os"
	"testing"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/jelajah_profesi/repository"

	"github.com/google/uuid"
	"gorm.io/datatypes"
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
	if err := db.AutoMigrate(
		&entity.User{}, &entity.CareerPlan{},
		&entity.ProfessionMainCategory{}, &entity.ProfessionSubCategory{}, &entity.RiasecCode{},
		&entity.Profession{}, &entity.ProfessionAlias{}, &entity.UserFavoriteProfession{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func newService(db *gorm.DB) ProfessionService {
	return NewProfession(
		repository.NewProfession(db),
		repository.NewProfessionCategory(db),
		repository.NewProfessionDetail(db),
		repository.NewFavoriteProfession(db),
	)
}

// seed makes one profession that two users planned and one user favourited.
func seed(t *testing.T, db *gorm.DB) (entity.Profession, uuid.UUID) {
	t.Helper()
	code := uuid.NewString()[:8]
	main := entity.ProfessionMainCategory{Code: "m-" + code, Name: "Desain", Description: "-"}
	sub := entity.ProfessionSubCategory{Code: "s-" + code, Name: "UI", Description: "-"}
	if err := db.Create(&main).Error; err != nil {
		t.Fatal(err)
	}
	sub.MainCategoryID = main.ID
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	p := entity.Profession{Slug: "p-" + code, Name: "Prof " + code, MainCategoryID: main.ID, SubCategoryID: sub.ID}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}

	var users []uuid.UUID
	for i := 0; i < 2; i++ {
		u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
		if err := db.Create(&u).Error; err != nil {
			t.Fatal(err)
		}
		plan := entity.CareerPlan{
			UserID: u.ID, Name: "Uji", StudyProgram: "SI", Level: "S1", GraduationYear: 2026, GoalTerm: "medium",
			CareerFields: datatypes.JSON(`[]`), TargetPositions: datatypes.JSON(`["` + p.Name + `"]`),
			Skills: datatypes.JSON(`[]`), Industries: datatypes.JSON(`[]`),
		}
		if err := db.Create(&plan).Error; err != nil {
			t.Fatal(err)
		}
		users = append(users, u.ID)
	}
	if err := db.Create(&entity.UserFavoriteProfession{UserID: users[0], ProfessionID: p.ID}).Error; err != nil {
		t.Fatal(err)
	}
	return p, users[0]
}

func TestListProfessions_IncludesPopularity(t *testing.T) {
	db := testDB(t)
	p, user := seed(t, db)

	res, err := newService(db).ListProfessions(context.Background(), dto_request.ListProfessionsRequest{Search: p.Name}, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Data) != 1 {
		t.Fatalf("got %d items, want 1", len(res.Data))
	}
	item := res.Data[0]
	if item.PlanCount != 2 || item.FavoriteCount != 1 || !item.IsFavorited {
		t.Fatalf("item = %+v, want plan_count 2, favorite_count 1, favourited", item)
	}
	if item.MainCategoryName != "Desain" {
		t.Fatalf("main_category_name = %q, want Desain", item.MainCategoryName)
	}
}

func TestGetProfessionDetail_IncludesPopularity(t *testing.T) {
	db := testDB(t)
	p, _ := seed(t, db)

	res, err := newService(db).GetProfessionDetail(context.Background(), p.Slug, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if res.PlanCount != 2 || res.FavoriteCount != 1 || res.IsFavorited {
		t.Fatalf("detail = plan %d fav %d isFav %v, want 2, 1, false", res.PlanCount, res.FavoriteCount, res.IsFavorited)
	}
}
