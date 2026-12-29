package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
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
	if err := db.AutoMigrate(&entity.User{}, &entity.Persona{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{}); err != nil {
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

func complete(t *testing.T, svc PersonaService, user, key string) *dto_response.PersonaTransition {
	t.Helper()
	res, err := svc.UpdateMission(context.Background(), dto_request.MissionPersonaCompleteRequest{UserID: user, MissionKey: key})
	if err != nil {
		t.Fatalf("complete %s: %v", key, err)
	}
	return res.Transition
}

// Uji Kecocokan Profesi is a mission in the app's Builder and Achiever lists;
// the app reads every mission's status from mission_status.
func TestFitCheckMissionIsRecordedAndReported(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)
	if _, err := svc.Create(context.Background(), request(user, nil)); err != nil {
		t.Fatal(err)
	}
	before, err := svc.Get(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if done, ok := before.MissionStatus["profession_fit_checked"]; !ok || done {
		t.Fatalf("before: mission_status = %v", before.MissionStatus)
	}
	if tr := complete(t, svc, user, "profession_fit_checked"); tr != nil {
		t.Fatalf("fit check alone changed persona: %+v", tr)
	}
	after, err := svc.Get(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if !after.MissionStatus["profession_fit_checked"] || after.PersonaType != string(entity.Builder) {
		t.Fatalf("after: type %s, mission_status = %v", after.PersonaType, after.MissionStatus)
	}
}

// A Pathfinder who finishes all four missions becomes a Builder, and the
// response says so, so the app can announce it.
func TestPathfinderBecomesBuilderAfterFourMissions(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)
	req := request(user, nil)
	req.HasCareerGoal = yes(false)
	if _, err := svc.Create(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	keys := []string{"education_saved", "career_recommendation_tried", "career_dictionary_accessed"}
	for _, k := range keys {
		if tr := complete(t, svc, user, k); tr != nil {
			t.Fatalf("%s: upgraded too early: %+v", k, tr)
		}
	}
	tr := complete(t, svc, user, "career_plan_created")
	if tr == nil || tr.From != "pathfinder" || tr.To != "builder" || tr.Message == "" {
		t.Fatalf("transition = %+v", tr)
	}
	// Completing an already completed mission again does not announce twice.
	if tr := complete(t, svc, user, "career_plan_created"); tr != nil {
		t.Fatalf("repeat: %+v", tr)
	}
}

// The app records missions without waiting for each other (end of RIASEC,
// then a fit check result). Overlapping requests must not lose a flag or
// undo the upgrade.
func TestConcurrentMissionsAreAllKept(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	for round := 0; round < 5; round++ {
		user := newUser(t, db)
		req := request(user, nil)
		req.HasCareerGoal = yes(false)
		if _, err := svc.Create(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		keys := []string{"education_saved", "career_recommendation_tried", "career_dictionary_accessed", "career_plan_created", "profession_fit_checked"}
		var wg sync.WaitGroup
		transitions := make(chan *dto_response.PersonaTransition, len(keys))
		for _, k := range keys {
			wg.Add(1)
			go func(k string) {
				defer wg.Done()
				res, err := svc.UpdateMission(context.Background(), dto_request.MissionPersonaCompleteRequest{UserID: user, MissionKey: k})
				if err != nil {
					t.Errorf("%s: %v", k, err)
					return
				}
				transitions <- res.Transition
			}(k)
		}
		wg.Wait()
		close(transitions)
		announced := 0
		for tr := range transitions {
			if tr != nil {
				announced++
			}
		}
		got, err := svc.Get(context.Background(), user)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range keys {
			if !got.MissionStatus[k] {
				t.Errorf("round %d: %s lost: %v", round, k, got.MissionStatus)
			}
		}
		if got.PersonaType != string(entity.Builder) || announced != 1 {
			t.Fatalf("round %d: type %s, announced %d", round, got.PersonaType, announced)
		}
	}
}

// addPortfolioActivities records n activities in the user's semester 1.
func addPortfolioActivities(t *testing.T, db *gorm.DB, user string, n int) {
	t.Helper()
	uid := uuid.MustParse(user)
	sem := entity.PortfolioSemester{UserID: uid, Semester: 1, Status: "active"}
	if err := db.Where(entity.PortfolioSemester{UserID: uid, Semester: 1}).FirstOrCreate(&sem).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		a := entity.PortfolioActivity{SemesterID: sem.ID, UserID: uid, Name: "Kegiatan", Category: "Proyek", StartDate: time.Now(), Role: "Anggota"}
		if err := db.Create(&a).Error; err != nil {
			t.Fatal(err)
		}
	}
}

// The server counts the activities itself: with four the mission is refused
// and the persona stays Builder.
func TestPortfolioMissionNeedsFiveActivities(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)
	if _, err := svc.Create(context.Background(), request(user, nil)); err != nil {
		t.Fatal(err)
	}
	addPortfolioActivities(t, db, user, 4)
	_, err := svc.UpdateMission(context.Background(), dto_request.MissionPersonaCompleteRequest{UserID: user, MissionKey: "portfolio_recorded"})
	var e myerror.Error
	if !errors.As(err, &e) || e.StatusCode != http.StatusBadRequest || !strings.Contains(e.Detail, "5 kegiatan") {
		t.Fatalf("err = %#v", err)
	}
	got, err := svc.Get(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if got.MissionStatus["portfolio_recorded"] || got.PersonaType != string(entity.Builder) {
		t.Fatalf("type %s, mission_status = %v", got.PersonaType, got.MissionStatus)
	}
}

// Five Portofolio activities are enough for a Builder to become Achiever,
// without the AI recommendation or CV missions, and the app is told.
func TestBuilderBecomesAchieverWithFivePortfolioActivities(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)
	if _, err := svc.Create(context.Background(), request(user, nil)); err != nil {
		t.Fatal(err)
	}
	addPortfolioActivities(t, db, user, 5)
	tr := complete(t, svc, user, "portfolio_recorded")
	if tr == nil || tr.From != "builder" || tr.To != "achiever" || tr.Message == "" {
		t.Fatalf("transition = %+v", tr)
	}
	got, err := svc.Get(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if !got.MissionStatus["portfolio_recorded"] || got.PersonaType != string(entity.Achiever) {
		t.Fatalf("type %s, mission_status = %v", got.PersonaType, got.MissionStatus)
	}
}

// A Pathfinder who already has five activities and finishes the last
// Pathfinder mission is not left stuck as Builder with the portfolio done.
func TestPathfinderWithFivePortfolioActivitiesReachesAchiever(t *testing.T) {
	db := testDB(t)
	svc := NewPersona(repository.NewPersona(db), db)
	user := newUser(t, db)
	req := request(user, nil)
	req.HasCareerGoal = yes(false)
	if _, err := svc.Create(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	addPortfolioActivities(t, db, user, 5)
	for _, k := range []string{"portfolio_recorded", "education_saved", "career_recommendation_tried", "career_dictionary_accessed"} {
		if tr := complete(t, svc, user, k); tr != nil {
			t.Fatalf("%s: upgraded too early: %+v", k, tr)
		}
	}
	tr := complete(t, svc, user, "career_plan_created")
	if tr == nil || tr.From != "pathfinder" || tr.To != "achiever" || tr.Message == "" {
		t.Fatalf("transition = %+v", tr)
	}
}
