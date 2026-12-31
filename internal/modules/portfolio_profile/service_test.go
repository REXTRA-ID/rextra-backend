package portfolio_profile

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type fixture struct {
	db       *gorm.DB
	svc      *Service
	user     entity.User
	first    entity.PortfolioActivity
	second   entity.PortfolioActivity
	tag      string
	position string
}

func date(v string) time.Time {
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		panic(err)
	}
	return t
}

func setup(t *testing.T) fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	t.Setenv("APP_URL", "https://api.example.com/api/v1/")
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error)
	must(db.AutoMigrate(&entity.User{}, &entity.PortfolioSemester{}, &entity.PortfolioActivity{}, &entity.PublicProfile{}, &entity.UserLink{},
		&entity.UserEducation{}, &entity.CareerPlan{}, &entity.CareerPlanStep{}, &entity.ProfessionMainCategory{}, &entity.ProfessionSubCategory{},
		&entity.RiasecCode{}, &entity.Skill{}, &entity.Tool{}, &entity.Profession{}, &entity.ProfessionAlias{}, &entity.ProfessionSkill{}, &entity.ProfessionTool{}))
	tag := uuid.NewString()[:8]
	born := date("2000-01-31")
	f := fixture{db: db, svc: NewService(db), tag: tag, position: "Perakit " + tag,
		user: entity.User{ID: uuid.New(), Fullname: "Sari <b>Uji</b>", Email: "rahasia-" + tag + "@example.com", Password: "x", PhoneNumber: "081234567", Role: entity.RoleUser, BirthDate: &born}}
	f.svc.now = func() time.Time { return date("2026-12-30") }
	must(db.Create(&f.user).Error)
	sem := entity.PortfolioSemester{UserID: f.user.ID, Semester: 5, Status: "ongoing"}
	must(db.Create(&sem).Error)
	end := date("2026-06-20")
	f.first = entity.PortfolioActivity{SemesterID: sem.ID, UserID: f.user.ID, Name: "Lomba Robot", Category: "Lomba", Role: "Ketua", StartDate: date("2026-03-01"),
		EndDate: &end, IsFinished: true, Activities: "Memakai Alfa " + tag + " untuk robot.", ProofLink: "https://example.com/bukti", Skills: []string{"Alfa " + tag, "Merajut"}}
	f.second = entity.PortfolioActivity{SemesterID: sem.ID, UserID: f.user.ID, Name: "Magang Rahasia", Category: "Magang", Role: "Staf", StartDate: date("2026-07-01"),
		Skills: []string{"beta " + tag}}
	must(db.Create(&f.first).Error)
	must(db.Create(&f.second).Error)
	must(db.Create(&entity.UserLink{UserID: f.user.ID, Platform: "github", URL: "https://github.com/uji"}).Error)
	must(db.Create(&entity.UserEducation{UserID: f.user.ID, Status: entity.EducationOngoing, Level: "s1", Program: "Informatika", Institution: "Kampus Uji",
		StartMonth: date("2024-08-01"), EndMonth: date("2028-07-01")}).Error)

	var main, sub, prof int64
	scan := func(dst *int64, q string, a ...any) { t.Helper(); must(db.Raw(q, a...).Scan(dst).Error) }
	scan(&main, `INSERT INTO profession_main_categories (code, name, description) VALUES (?, ?, '') RETURNING id`, tag, "M"+tag)
	scan(&sub, `INSERT INTO profession_sub_categories (main_category_id, code, name, description) VALUES (?, ?, ?, '') RETURNING id`, main, tag, "S"+tag)
	scan(&prof, `INSERT INTO professions (slug, name, main_category_id, sub_category_id) VALUES (?, ?, ?, ?) RETURNING id`, tag, f.position, main, sub)
	for _, n := range []string{"Alfa ", "Beta ", "Gama "} {
		var id int64
		scan(&id, `INSERT INTO skills (name) VALUES (?) RETURNING id`, n+tag)
		if n != "Alfa " {
			must(db.Exec(`INSERT INTO profession_skill_rels (profession_id, skill_id, skill_type, priority) VALUES (?, ?, 'hard', 'wajib')`, prof, id).Error)
		}
	}
	positions, _ := json.Marshal([]string{f.position})
	empty := []byte("[]")
	must(db.Create(&entity.CareerPlan{UserID: f.user.ID, Name: "x", StudyProgram: "x", Level: "S1", GraduationYear: 2028, GoalTerm: "medium",
		TargetPositions: positions, CareerFields: empty, Skills: empty, Industries: empty}).Error)
	t.Cleanup(func() {
		must(db.Exec(`DELETE FROM professions WHERE id = ?`, prof).Error)
		must(db.Exec(`DELETE FROM skills WHERE name LIKE ?`, "%"+tag).Error)
		must(db.Exec(`DELETE FROM profession_sub_categories WHERE id = ?`, sub).Error)
		must(db.Exec(`DELETE FROM profession_main_categories WHERE id = ?`, main).Error)
	})
	return f
}

func status(err error) int {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode
	}
	return 0
}

func (f fixture) open(url string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/p/:code", f.svc.servePage)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", strings.TrimPrefix(url, "https://api.example.com"), nil))
	return w
}

func TestSkillsOfThePortfolio(t *testing.T) {
	f := setup(t)
	got, err := f.svc.Skills(context.Background(), f.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, k := range got {
		out = append(out, strings.TrimSuffix(k.Name, " "+f.tag)+":"+k.Activities[0].Name+":"+strings.Join(k.NeededFor, ","))
	}
	// Beta is only a tag, but the plan needs it, so it comes first.
	want := "Beta:Magang Rahasia:" + f.position + " | Alfa:Lomba Robot: | Merajut:Lomba Robot:"
	if strings.Join(out, " | ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(out, " | "), want)
	}
	found, err := f.svc.Detect(context.Background(), "Saya memakai GAMA "+f.tag+" dan lainnya")
	if err != nil || len(found) != 1 || found[0] != "Gama "+f.tag {
		t.Fatalf("detect = %v, %v", found, err)
	}
}

func TestPublicPageShowsOnlyWhatIsChosen(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	start, err := f.svc.Public(ctx, f.user.ID)
	if err != nil || start.Enabled || start.URL != "" || start.Access != entity.AIAllowed || len(start.ActivityIDs) != 0 ||
		len(start.Activities) != 2 || start.Activities[0].Period != "Jul 2026 – sekarang" || !start.Activities[1].HasProof {
		t.Fatalf("start = %+v, %v", start, err)
	}
	saved, err := f.svc.SavePublic(ctx, f.user.ID, Settings{Enabled: true, Headline: " Mahasiswa  Informatika ", ShowEducation: true, ShowLinks: true,
		ActivityIDs: []string{f.first.ID.String(), uuid.NewString()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.ActivityIDs) != 1 || saved.Headline != "Mahasiswa Informatika" || !strings.HasPrefix(saved.URL, "https://api.example.com/api/v1/p/") {
		t.Fatalf("saved = %+v", saved)
	}
	w := f.open(saved.URL)
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("X-Robots-Tag") == "" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("page = %d %v", w.Code, w.Header())
	}
	for _, s := range []string{"Sari &lt;b&gt;Uji", "Mahasiswa Informatika", "Lomba Robot", "Merajut", "S1 Informatika", "Kampus Uji", "https://github.com/uji", "Mar 2026 – Jun 2026"} {
		if !strings.Contains(body, s) {
			t.Errorf("page lacks %q", s)
		}
	}
	for _, s := range []string{"Magang Rahasia", f.user.Email, f.user.PhoneNumber, "2000", "example.com/bukti"} {
		if strings.Contains(body, s) {
			t.Errorf("page leaks %q", s)
		}
	}
	saved.ShowEducation, saved.ShowLinks, saved.ShowProof = false, false, true
	again, err := f.svc.SavePublic(ctx, f.user.ID, saved.Settings)
	if err != nil || again.URL != saved.URL {
		t.Fatalf("again = %+v, %v", again, err)
	}
	body = f.open(saved.URL).Body.String()
	if strings.Contains(body, "Kampus Uji") || strings.Contains(body, "github.com") || !strings.Contains(body, "example.com/bukti") {
		t.Error("the switches do not change the page")
	}
}

func TestPublicPageCanBeRevoked(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.NewLink(ctx, f.user.ID); status(err) != http.StatusNotFound {
		t.Fatalf("new link before sharing: %v", err)
	}
	first, err := f.svc.SavePublic(ctx, f.user.ID, Settings{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.NewLink(ctx, f.user.ID)
	if err != nil || second.URL == first.URL {
		t.Fatalf("second = %+v, %v", second, err)
	}
	if f.open(first.URL).Code != 404 || f.open(second.URL).Code != 200 {
		t.Error("the old link must stop working and the new one must work")
	}
	if _, err := f.svc.SavePublic(ctx, f.user.ID, Settings{}); err != nil {
		t.Fatal(err)
	}
	if w := f.open(second.URL); w.Code != 404 || strings.Contains(w.Body.String(), "Sari") {
		t.Error("a switched off page must not show")
	}
}

// The public page never uses the AI, so it follows age only. The fixture's user
// has not agreed to the use of AI.
func TestSharingNeedsNoAIConsent(t *testing.T) {
	f := setup(t)
	if f.user.AIConsentAt != nil {
		t.Fatal("the fixture must have no consent")
	}
	shared, err := f.svc.SavePublic(context.Background(), f.user.ID, Settings{Enabled: true})
	if err != nil || shared.Access != entity.AIAllowed || f.open(shared.URL).Code != 200 {
		t.Fatalf("%v %v", shared.Access, err)
	}
}

func TestOnlyAdultsMayShare(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	shared, err := f.svc.SavePublic(ctx, f.user.ID, Settings{Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	for name, born := range map[string]any{"minor": "2010-01-01", "unknown": nil} {
		f.db.Exec(`UPDATE users SET birth_date = ? WHERE id = ?`, born, f.user.ID)
		if _, err := f.svc.SavePublic(ctx, f.user.ID, Settings{Enabled: true}); status(err) != http.StatusForbidden {
			t.Errorf("%s may share: %v", name, err)
		}
		if f.open(shared.URL).Code != 404 {
			t.Errorf("%s: the page still shows", name)
		}
	}
	if _, err := f.svc.SavePublic(ctx, f.user.ID, Settings{}); err != nil {
		t.Errorf("switching off must always work: %v", err)
	}
}
