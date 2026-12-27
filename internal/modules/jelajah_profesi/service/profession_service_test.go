package service

import (
	"context"
	"os"
	"testing"
	"time"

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
		&entity.CareerProfileTestSession{}, &entity.RiasecResult{},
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

func riasecCode(t *testing.T, db *gorm.DB, code string) entity.RiasecCode {
	t.Helper()
	var rc entity.RiasecCode
	if err := db.Where("riasec_code = ?", code).
		Attrs(entity.RiasecCode{RiasecTitle: code, Strengths: datatypes.JSON(`[]`), Challenges: datatypes.JSON(`[]`),
			Strategies: datatypes.JSON(`[]`), WorkEnvironments: datatypes.JSON(`[]`)}).
		FirstOrCreate(&rc).Error; err != nil {
		t.Fatal(err)
	}
	return rc
}

// giveRiasec stores a completed RIASEC result with the given code for user.
func giveRiasec(t *testing.T, db *gorm.DB, user uuid.UUID, code string, at time.Time) {
	t.Helper()
	sess := entity.CareerProfileTestSession{UserID: user, SessionToken: uuid.NewString(), Status: "COMPLETED"}
	if err := db.Create(&sess).Error; err != nil {
		t.Fatal(err)
	}
	res := entity.RiasecResult{TestSessionID: sess.ID, RiasecCodeID: riasecCode(t, db, code).ID, RiasecCodeType: "dual", CalculatedAt: at}
	if err := db.Create(&res).Error; err != nil {
		t.Fatal(err)
	}
}

func professionWithCode(t *testing.T, db *gorm.DB, code string) entity.Profession {
	t.Helper()
	p, _ := seed(t, db)
	if code != "" {
		id := riasecCode(t, db, code).ID
		if err := db.Model(&p).Update("riasec_code_id", id).Error; err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func newPlainUser(t *testing.T, db *gorm.DB) uuid.UUID {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func TestRiasecProfile_UsesLatestResult(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	user := newPlainUser(t, db)

	got, err := svc.RiasecProfile(context.Background(), user)
	if err != nil || got.HasRiasecCode || got.RiasecCode != nil {
		t.Fatalf("no test yet: got %+v, %v", got, err)
	}

	now := time.Now()
	giveRiasec(t, db, user, "IC", now.Add(-time.Hour))
	giveRiasec(t, db, user, "RI", now)
	got, err = svc.RiasecProfile(context.Background(), user)
	if err != nil || !got.HasRiasecCode || got.RiasecCode == nil || *got.RiasecCode != "RI" {
		t.Fatalf("latest: got %+v, %v", got, err)
	}
}

func TestProfessionFit(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	ctx := context.Background()
	user := newPlainUser(t, db)
	prof := professionWithCode(t, db, "IR")

	// Belum tes: kode profesi tetap dikirim, hasil kosong.
	got, err := svc.ProfessionFit(ctx, prof.Slug, user)
	if err != nil {
		t.Fatal(err)
	}
	if got.HasRiasecCode || got.Result != nil || got.ProfessionCode == nil || *got.ProfessionCode != "IR" {
		t.Fatalf("before test: %+v", got)
	}
	if got.ProfessionName != prof.Name || got.ProfessionSlug != prof.Slug {
		t.Fatalf("profession = %q %q", got.ProfessionSlug, got.ProfessionName)
	}

	giveRiasec(t, db, user, "RI", time.Now())
	got, err = svc.ProfessionFit(ctx, prof.Slug, user)
	if err != nil {
		t.Fatal(err)
	}
	if got.Result == nil || got.Result.Level != "medium" || got.Result.Condition != "adjacent_dominant" ||
		got.Result.UserDominant != "R" || got.Result.ProfessionDominant != "I" || got.Result.DominantDistance != 1 {
		t.Fatalf("RI vs IR: %+v", got.Result)
	}
	if *got.UserCode != "RI" {
		t.Fatalf("user code = %v", *got.UserCode)
	}
}

func TestProfessionFit_ProfessionWithoutCode(t *testing.T) {
	db := testDB(t)
	user := newPlainUser(t, db)
	giveRiasec(t, db, user, "RI", time.Now())
	prof := professionWithCode(t, db, "")

	got, err := newService(db).ProfessionFit(context.Background(), prof.Slug, user)
	if err != nil {
		t.Fatal(err)
	}
	if !got.HasRiasecCode || got.ProfessionCode != nil || got.Result != nil {
		t.Fatalf("got %+v", got)
	}
}

func TestProfessionFit_UnknownSlug(t *testing.T) {
	db := testDB(t)
	_, err := newService(db).ProfessionFit(context.Background(), "tidak-ada-"+uuid.NewString(), newPlainUser(t, db))
	if err == nil {
		t.Fatal("want not found error")
	}
}
