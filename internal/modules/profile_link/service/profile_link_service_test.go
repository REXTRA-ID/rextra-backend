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
	if err := db.AutoMigrate(&entity.User{}, &entity.UserLink{}); err != nil {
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

func failure(err error) (int, string) {
	var e myerror.Error
	if errors.As(err, &e) {
		return e.StatusCode, e.Detail
	}
	return 0, ""
}

func links(pairs ...string) dto_request.ProfileLinksRequest {
	var req dto_request.ProfileLinksRequest
	for i := 0; i+1 < len(pairs); i += 2 {
		req.Links = append(req.Links, dto_request.ProfileLinkInput{Platform: pairs[i], URL: pairs[i+1]})
	}
	return req
}

func TestNewUserHasNoLinks(t *testing.T) {
	db := testDB(t)
	got, err := New(db).List(context.Background(), newUser(t, db))
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("links = %#v, %v", got, err)
	}
}

func TestLinksAreNormalizedAndKeptInOrder(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)
	got, err := svc.Replace(ctx, user, links(
		"github", "hans-dev",
		"linkedin", "https://www.linkedin.com/in/hans",
		"instagram", "@karya.hans",
		"portfolio", "notion.so/hans/portofolio",
		"tiktok", "hans.creates",
	))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"github https://github.com/hans-dev",
		"linkedin https://www.linkedin.com/in/hans",
		"instagram https://instagram.com/karya.hans",
		"portfolio https://notion.so/hans/portofolio",
		"tiktok https://tiktok.com/@hans.creates",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d links: %+v", len(got), got)
	}
	for i, w := range want {
		if g := got[i].Platform + " " + got[i].URL; g != w {
			t.Errorf("link %d = %q, want %q", i, g, w)
		}
	}
	listed, _ := svc.List(ctx, user)
	if len(listed) != 5 || listed[0].Platform != "github" || listed[4].Platform != "tiktok" {
		t.Errorf("listed = %+v", listed)
	}
}

func TestReplaceRemovesLinksThatAreLeftOut(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)
	if _, err := svc.Replace(ctx, user, links("github", "a-dev", "behance", "a-design")); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Replace(ctx, user, links("behance", "https://www.behance.net/a-design"))
	if err != nil || len(got) != 1 || got[0].Platform != "behance" {
		t.Fatalf("after replace = %+v, %v", got, err)
	}
	if got, _ := svc.Replace(ctx, user, links()); len(got) != 0 {
		t.Fatalf("after clearing = %+v", got)
	}
}

func TestBadLinksNameThePlatform(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)
	cases := map[string]struct {
		req  dto_request.ProfileLinksRequest
		want string
	}{
		"wrong site":       {links("github", "https://gitlab.com/abc"), "github:"},
		"lookalike domain": {links("github", "https://github.com.evil.io/abc"), "github:"},
		"bad username":     {links("instagram", "nama saya"), "instagram:"},
		"empty":            {links("linkedin", "  "), "linkedin:"},
		"bad portfolio":    {links("portfolio", "ftp://a.b/c"), "portfolio:"},
		"unknown platform": {links("myspace", "myspace.com/a"), "myspace:"},
		"twice":            {links("github", "a", "github", "b"), "github:"},
	}
	for name, c := range cases {
		code, detail := failure(func() error { _, err := svc.Replace(ctx, user, c.req); return err }())
		if code != http.StatusBadRequest || !strings.HasPrefix(detail, c.want) {
			t.Errorf("%s: %d %q", name, code, detail)
		}
	}
	var many []string
	for _, p := range []string{"linkedin", "github", "gitlab", "kaggle", "behance", "dribbble", "instagram", "tiktok", "x", "youtube", "medium"} {
		many = append(many, p, "abc")
	}
	if code, _ := failure(func() error { _, err := svc.Replace(ctx, user, links(many...)); return err }()); code != http.StatusBadRequest {
		t.Errorf("11 links accepted")
	}
	if got, _ := svc.List(ctx, user); len(got) != 0 {
		t.Errorf("a refused save stored links: %+v", got)
	}
}

func TestLinksArePrivateToTheirUser(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	a, b := newUser(t, db), newUser(t, db)
	if _, err := svc.Replace(ctx, a, links("github", "a-dev")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Replace(ctx, b, links("x", "b_dev")); err != nil {
		t.Fatal(err)
	}
	got, _ := svc.List(ctx, a)
	if len(got) != 1 || got[0].Platform != "github" {
		t.Fatalf("user a sees %+v", got)
	}
}

// A profile can live on a subdomain (nama.medium.com) with no path; only the
// platform's own home page is refused.
func TestProfileOnSubdomainIsAccepted(t *testing.T) {
	db := testDB(t)
	svc := New(db)
	ctx := context.Background()
	user := newUser(t, db)
	got, err := svc.Replace(ctx, user, links("medium", "https://nama.medium.com"))
	if err != nil || len(got) != 1 || got[0].URL != "https://nama.medium.com" {
		t.Fatalf("subdomain = %+v, %v", got, err)
	}
	for _, home := range []string{"https://medium.com", "https://www.github.com/"} {
		platform := "medium"
		if strings.Contains(home, "github") {
			platform = "github"
		}
		if code, _ := failure(func() error { _, err := svc.Replace(ctx, user, links(platform, home)); return err }()); code != http.StatusBadRequest {
			t.Errorf("%s accepted", home)
		}
	}
}
