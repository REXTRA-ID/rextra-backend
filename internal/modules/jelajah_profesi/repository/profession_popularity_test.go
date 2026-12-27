package repository

import (
	"context"
	"os"
	"testing"

	"rextra-backend/internal/entity"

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
		&entity.Profession{}, &entity.UserFavoriteProfession{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func newUser(t *testing.T, db *gorm.DB) uuid.UUID {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func newProfession(t *testing.T, db *gorm.DB, name string) entity.Profession {
	t.Helper()
	code := uuid.NewString()[:8]
	main := entity.ProfessionMainCategory{Code: "m-" + code, Name: "Desain", Description: "-"}
	if err := db.Create(&main).Error; err != nil {
		t.Fatal(err)
	}
	sub := entity.ProfessionSubCategory{MainCategoryID: main.ID, Code: "s-" + code, Name: "UI", Description: "-"}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	p := entity.Profession{Slug: "p-" + code, Name: name, MainCategoryID: main.ID, SubCategoryID: sub.ID}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p
}

func addPlan(t *testing.T, db *gorm.DB, user uuid.UUID, positions string) {
	t.Helper()
	plan := entity.CareerPlan{
		UserID: user, Name: "Uji", StudyProgram: "SI", Level: "S1", GraduationYear: 2026, GoalTerm: "medium",
		CareerFields: datatypes.JSON(`[]`), TargetPositions: datatypes.JSON(positions),
		Skills: datatypes.JSON(`[]`), Industries: datatypes.JSON(`[]`),
	}
	if err := db.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
}

func TestPopularity_CountsPlannersAndFavorites(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	name := "Prof " + uuid.NewString()[:8]
	target := newProfession(t, db, name)
	other := newProfession(t, db, "Lain "+uuid.NewString()[:8])

	a, b, c := newUser(t, db), newUser(t, db), newUser(t, db)
	// a has two plans naming the profession: counted once.
	addPlan(t, db, a, `["`+name+`"]`)
	addPlan(t, db, a, `["`+name+`", "Data Analyst"]`)
	// b wrote it in another case with spaces: still the same profession.
	addPlan(t, db, b, `["  `+lower(name)+` "]`)
	// c planned something else.
	addPlan(t, db, c, `["Data Analyst"]`)

	for _, u := range []uuid.UUID{a, c} {
		if err := db.Create(&entity.UserFavoriteProfession{UserID: u, ProfessionID: target.ID}).Error; err != nil {
			t.Fatal(err)
		}
	}

	got, err := NewProfession(db).Popularity(ctx, []entity.Profession{target, other})
	if err != nil {
		t.Fatal(err)
	}
	if got[target.ID] != (ProfessionPopularity{PlanCount: 2, FavoriteCount: 2}) {
		t.Fatalf("target = %+v, want plans 2 favorites 2", got[target.ID])
	}
	if got[other.ID] != (ProfessionPopularity{}) {
		t.Fatalf("other = %+v, want zero", got[other.ID])
	}
}

func TestPopularity_EmptyInput(t *testing.T) {
	db := testDB(t)
	got, err := NewProfession(db).Popularity(context.Background(), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, ch := range b {
		if ch >= 'A' && ch <= 'Z' {
			b[i] = ch + 32
		}
	}
	return string(b)
}
