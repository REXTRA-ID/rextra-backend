package ai_report

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	myjwt "rextra-backend/internal/pkg/jwt"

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

type fixture struct {
	t   *testing.T
	db  *gorm.DB
	app *gin.Engine
}

func setup(t *testing.T) fixture {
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
	InitModule(app, db, middleware.New(db))
	return fixture{t, db, app}
}

func (f fixture) user(role entity.Role) entity.User {
	f.t.Helper()
	born := time.Date(2000, 1, 31, 0, 0, 0, 0, time.UTC)
	u := entity.User{ID: uuid.New(), Fullname: "Sari Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "081234", Role: role, BirthDate: &born}
	must(f.t, f.db.Create(&u).Error)
	f.t.Cleanup(func() { f.db.Exec("DELETE FROM users WHERE id = ?", u.ID) })
	return u
}

// call returns the status and the "data" of the answer.
func (f fixture) call(method, path string, as *entity.User, body any) (int, map[string]any) {
	f.t.Helper()
	raw, err := json.Marshal(body)
	must(f.t, err)
	req := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
	if as != nil {
		tok, err := myjwt.GenerateToken(map[string]string{"user_id": as.ID.String(), myjwt.ClaimPurpose: myjwt.PurposeAccess}, time.Hour)
		must(f.t, err)
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	f.app.ServeHTTP(rec, req)
	var out struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Data
}

const (
	mine  = "/api/v1/ai-reports"
	admin = "/api/v1/admin/ai-reports"
)

func valid() map[string]any {
	return map[string]any{"feature": "ikigai", "reference": "sesi-1", "reason": "harmful", "note": " kasar ", "content": "Teks dari AI"}
}

func TestAReportIsSavedAndResolved(t *testing.T) {
	f := setup(t)
	u, boss := f.user(entity.RoleUser), f.user(entity.RoleAdmin)
	code, data := f.call("POST", mine, &u, valid())
	id, _ := data["id"].(string)
	if code != 200 || id == "" {
		t.Fatalf("%d %v", code, data)
	}
	find := func(status string) map[string]any {
		t.Helper()
		code, data := f.call("GET", admin+"?limit=100&status="+status, &boss, nil)
		if code != 200 {
			t.Fatalf("list: %d", code)
		}
		for _, r := range data["reports"].([]any) {
			if r := r.(map[string]any); r["id"] == id {
				return r
			}
		}
		return nil
	}
	got := find("open")
	if got == nil || got["feature"] != "ikigai" || got["reason"] != "harmful" || got["note"] != "kasar" || got["content"] != "Teks dari AI" {
		t.Fatalf("%v", got)
	}
	for k, v := range got {
		if s, _ := v.(string); s == u.ID.String() || s == u.Email {
			t.Errorf("%s tells who reported", k)
		}
	}
	if code, _ := f.call("PATCH", admin+"/"+id, &boss, map[string]any{"status": "resolved"}); code != 200 {
		t.Fatalf("resolve: %d", code)
	}
	if find("open") != nil || find("resolved") == nil {
		t.Error("the report must move to resolved")
	}
	if code, _ := f.call("PATCH", admin+"/"+id, &boss, map[string]any{"status": "x"}); code != 400 {
		t.Errorf("unknown status: %d", code)
	}
	if code, _ := f.call("PATCH", admin+"/"+uuid.NewString(), &boss, map[string]any{"status": "resolved"}); code != 404 {
		t.Errorf("unknown report: %d", code)
	}
}

func TestReportsAreChecked(t *testing.T) {
	f := setup(t)
	u := f.user(entity.RoleUser)
	for name, change := range map[string]map[string]any{
		"feature":            {"feature": "lain"},
		"reason":             {"reason": "lain"},
		"other needs a note": {"reason": "other", "note": "  "},
		"long note":          {"note": strings.Repeat("a", maxNote+1)},
		"no content":         {"content": " "},
		"long reference":     {"reference": strings.Repeat("a", maxReference+1)},
	} {
		body := valid()
		for k, v := range change {
			body[k] = v
		}
		if code, _ := f.call("POST", mine, &u, body); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	// The app sends what is on screen; too much of it is cut, not refused.
	long := valid()
	long["content"] = "a\x00" + strings.Repeat("é", maxContent+50)
	code, data := f.call("POST", mine, &u, long)
	if code != 200 {
		t.Fatalf("long content: %d", code)
	}
	var saved entity.AIReport
	must(t, f.db.First(&saved, "id = ?", data["id"]).Error)
	if n := len([]rune(saved.Content)); n != maxContent {
		t.Errorf("content has %d characters", n)
	}
}

func TestReportsPerDayAreLimited(t *testing.T) {
	f := setup(t)
	u := f.user(entity.RoleUser)
	for i := range maxPerDay {
		if code, _ := f.call("POST", mine, &u, valid()); code != 200 {
			t.Fatalf("report %d: %d", i+1, code)
		}
	}
	if code, _ := f.call("POST", mine, &u, valid()); code != 400 {
		t.Errorf("over the limit: %d", code)
	}
	must(t, f.db.Exec("UPDATE ai_reports SET created_at = now() - interval '25 hours' WHERE user_id = ?", u.ID).Error)
	if code, _ := f.call("POST", mine, &u, valid()); code != 200 {
		t.Errorf("a day later: %d", code)
	}
}

func TestReportAccess(t *testing.T) {
	f := setup(t)
	u := f.user(entity.RoleUser)
	for _, c := range []struct {
		method, path string
		as           *entity.User
		want         int
	}{
		{"POST", mine, nil, 401},
		{"GET", admin, nil, 401},
		{"GET", admin, &u, 403},
		{"PATCH", admin + "/" + uuid.NewString(), &u, 403},
	} {
		if code, _ := f.call(c.method, c.path, c.as, valid()); code != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, code, c.want)
		}
	}
}
