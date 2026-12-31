package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/auth/controller"
	authrepo "rextra-backend/internal/modules/auth/repository"
	"rextra-backend/internal/modules/auth/routes"
	"rextra-backend/internal/modules/auth/service"
	userrepo "rextra-backend/internal/modules/user/repository"
	mailer "rextra-backend/internal/pkg/email"
	myjwt "rextra-backend/internal/pkg/jwt"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const password = "Rahasia123"

// authApp serves the real auth routes on the test database.
type authApp struct {
	t   *testing.T
	db  *gorm.DB
	app *gin.Engine
}

func newAuthApp(t *testing.T) authApp {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	t.Setenv("JWT_SECRET", "test-secret")
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(t, err)
	must(t, migrations.Migrate(db))

	app := gin.New()
	svc := service.NewAuth(userrepo.NewUserRepository(db), nil, nil, authrepo.NewSession(db), mailer.Mailer{}, nil, db)
	routes.ServeAuth(app, controller.NewAuth(svc), middleware.New(db))
	return authApp{t, db, app}
}

func (a authApp) call(method, path, token, body string) (int, map[string]any) {
	req := httptest.NewRequest(method, "/api/v1/auth"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	a.app.ServeHTTP(rec, req)
	var out struct{ Data map[string]any }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Data
}

func (a authApp) account() entity.User {
	a.t.Helper()
	hash, err := utils.HashPassword(password)
	must(a.t, err)
	u := entity.User{ID: uuid.New(), Fullname: "Sari Uji", Email: uuid.NewString() + "@example.com", Password: hash, PhoneNumber: "081234", Role: entity.RoleUser, IsVerified: true}
	must(a.t, a.db.WithContext(context.Background()).Create(&u).Error)
	return u
}

func (a authApp) login(u entity.User) (access, refresh string) {
	a.t.Helper()
	code, data := a.call("POST", "/login", "", `{"email":"`+u.Email+`","password":"`+password+`"}`)
	if code != 200 {
		a.t.Fatalf("login: %d", code)
	}
	return data["access_token"].(string), data["refresh_token"].(string)
}

func (a authApp) wantMe(what, token string, want int) {
	a.t.Helper()
	if code, _ := a.call("GET", "/me", token, ""); code != want {
		a.t.Errorf("%s: /me answered %d, want %d", what, code, want)
	}
}

// Signing out must stop that login at the server, not only clear the phone.
func TestLogoutEndsOnlyThatLogin(t *testing.T) {
	a := newAuthApp(t)

	mine := a.account()
	phone, _ := a.login(mine)
	laptop, _ := a.login(mine)
	other, otherRefresh := a.login(a.account())

	// The app sends no body.
	if code, _ := a.call("DELETE", "/logout", phone, ""); code != 200 {
		t.Errorf("logout without a body: %d", code)
	}
	a.wantMe("after logout", phone, 401)
	a.wantMe("the other device", laptop, 200)

	// The web sends its refresh token; someone else's must do nothing.
	if code, _ := a.call("DELETE", "/logout", laptop, `{"refresh_token":"`+otherRefresh+`"}`); code != 200 {
		t.Errorf("logout with a body: %d", code)
	}
	a.wantMe("another account", other, 200)
	a.wantMe("after logout on the laptop", laptop, 401)
}

// resetLink is the token the "forgot password" email would carry.
func resetLink(t *testing.T, u entity.User) string {
	t.Helper()
	sum := sha256.Sum256([]byte(u.Password))
	token, err := myjwt.GenerateToken(map[string]string{
		"user_id":          u.ID.String(),
		"email":            u.Email,
		myjwt.ClaimPurpose: myjwt.PurposeResetPassword,
		"pwd":              hex.EncodeToString(sum[:])[:32],
	}, time.Hour)
	must(t, err)
	return token
}

// Whoever knew the old password must be out everywhere once it is changed.
func TestNewPasswordEndsEveryLogin(t *testing.T) {
	a := newAuthApp(t)
	mine, someone := a.account(), a.account()
	phone, _ := a.login(mine)
	laptop, _ := a.login(mine)
	other, _ := a.login(someone)
	for _, u := range []entity.User{mine, someone} {
		must(t, a.db.Create(&entity.PushDevice{Token: "hp-" + u.ID.String(), UserID: u.ID, ProjectID: "uji", Platform: "android"}).Error)
	}
	change := func(link, newPassword string) int {
		code, _ := a.call("POST", "/change?token="+link, "", `{"new_password":"`+newPassword+`"}`)
		return code
	}
	link := resetLink(t, mine)

	if code := change("bukan-tautan", "RahasiaBaru1"); code != 401 {
		t.Errorf("a broken link: %d", code)
	}
	a.wantMe("after a broken link", phone, 200)

	if code := change(link, "RahasiaBaru1"); code != 200 {
		t.Fatalf("change: %d", code)
	}
	a.wantMe("the phone", phone, 401)
	a.wantMe("the laptop", laptop, 401)
	a.wantMe("another account", other, 200)

	// A signed-out phone must not keep showing this account's notifications.
	var owners []uuid.UUID
	must(t, a.db.Model(&entity.PushDevice{}).Where("user_id IN ?", []uuid.UUID{mine.ID, someone.ID}).Pluck("user_id", &owners).Error)
	if len(owners) != 1 || owners[0] != someone.ID {
		t.Errorf("phones still notified: %v, want only %v", owners, someone.ID)
	}

	if code, _ := a.call("POST", "/login", "", `{"email":"`+mine.Email+`","password":"`+password+`"}`); code == 200 {
		t.Error("the old password still works")
	}
	code, data := a.call("POST", "/login", "", `{"email":"`+mine.Email+`","password":"RahasiaBaru1"}`)
	if code != 200 {
		t.Fatalf("login with the new password: %d", code)
	}
	again := data["access_token"].(string)
	a.wantMe("the new login", again, 200)

	// The link works once; using it again must not sign anyone out either.
	if code := change(link, "Dibajak12345"); code != 401 {
		t.Errorf("second use of the link: %d", code)
	}
	a.wantMe("after the used link", again, 200)
}

// A failure half way must leave the old password and the logins as they were.
func TestNewPasswordChangesNothingWhenItFails(t *testing.T) {
	a := newAuthApp(t)
	mine := a.account()
	phone, _ := a.login(mine)
	link := resetLink(t, mine)

	must(t, a.db.Exec("ALTER TABLE push_devices RENAME TO push_devices_away").Error)
	code, _ := a.call("POST", "/change?token="+link, "", `{"new_password":"RahasiaBaru1"}`)
	must(t, a.db.Exec("ALTER TABLE push_devices_away RENAME TO push_devices").Error)
	if code != 500 {
		t.Errorf("change: %d, want 500", code)
	}
	a.wantMe("the phone", phone, 200)
	a.login(mine)
	if code, _ := a.call("POST", "/change?token="+link, "", `{"new_password":"RahasiaBaru1"}`); code != 200 {
		t.Errorf("trying the same link again: %d", code)
	}
}
