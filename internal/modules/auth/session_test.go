package auth

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/auth/controller"
	authrepo "rextra-backend/internal/modules/auth/repository"
	"rextra-backend/internal/modules/auth/routes"
	"rextra-backend/internal/modules/auth/service"
	userrepo "rextra-backend/internal/modules/user/repository"
	mailer "rextra-backend/internal/pkg/email"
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

// Signing out must stop that login at the server, not only clear the phone.
func TestLogoutEndsOnlyThatLogin(t *testing.T) {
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
	call := func(method, path, token, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, "/api/v1/auth"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var out struct{ Data map[string]any }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Data
	}
	account := func() string {
		hash, err := utils.HashPassword("Rahasia123")
		must(t, err)
		u := entity.User{ID: uuid.New(), Fullname: "Sari Uji", Email: uuid.NewString() + "@example.com", Password: hash, PhoneNumber: "081234", Role: entity.RoleUser, IsVerified: true}
		must(t, db.WithContext(context.Background()).Create(&u).Error)
		return u.Email
	}
	login := func(email string) (access, refresh string) {
		code, data := call("POST", "/login", "", `{"email":"`+email+`","password":"Rahasia123"}`)
		if code != 200 {
			t.Fatalf("login: %d", code)
		}
		return data["access_token"].(string), data["refresh_token"].(string)
	}
	wantMe := func(what, token string, want int) {
		t.Helper()
		if code, _ := call("GET", "/me", token, ""); code != want {
			t.Errorf("%s: /me answered %d, want %d", what, code, want)
		}
	}

	mine := account()
	phone, _ := login(mine)
	laptop, laptopRefresh := login(mine)
	other, otherRefresh := login(account())

	// The app sends no body.
	if code, _ := call("DELETE", "/logout", phone, ""); code != 200 {
		t.Errorf("logout without a body: %d", code)
	}
	wantMe("after logout", phone, 401)
	wantMe("the other device", laptop, 200)

	// The web sends its refresh token; someone else's must do nothing.
	if code, _ := call("DELETE", "/logout", laptop, `{"refresh_token":"`+otherRefresh+`"}`); code != 200 {
		t.Errorf("logout with a body: %d", code)
	}
	wantMe("another account", other, 200)
	wantMe("after logout on the laptop", laptop, 401)
	_ = laptopRefresh
}
