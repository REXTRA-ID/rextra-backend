package photo_test

// These tests empty the photo tables, so packages that share the test
// database must not run at the same time (go test -p 1).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/photo"
	"rextra-backend/internal/modules/photo/phototest"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	t     *testing.T
	db    *gorm.DB
	kind  photo.Kind
	table string
	store *phototest.Store
	s     *photo.Storage
	user  uuid.UUID
}

func newUser(t *testing.T, db *gorm.DB) uuid.UUID {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Sari Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "081234", Role: entity.RoleUser}
	must(t, db.Create(&u).Error)
	return u.ID
}

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(t, err)
	must(t, db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error)
	must(t, db.AutoMigrate(&entity.User{}, &entity.UserPhoto{}, &entity.ProfilePhoto{}))
	must(t, migrations.AddPhotoDeletions(db))
	for _, table := range []string{"user_photos", "profile_photos", "photo_deletions"} {
		must(t, db.Exec("DELETE FROM "+table).Error)
	}
	return db
}

// forEachKind runs test for the CV photo and the profile photo.
func forEachKind(t *testing.T, test func(*testing.T, fixture)) {
	for table, kind := range map[string]photo.Kind{"user_photos": photo.CV, "profile_photos": photo.Profile} {
		t.Run(table, func(t *testing.T) {
			db, store := testDB(t), phototest.New()
			test(t, fixture{t, db, kind, table, store, &photo.Storage{DB: db, Objects: store}, newUser(t, db)})
		})
	}
}

func (f fixture) trySave(ctx context.Context, content string) error {
	return f.s.Save(ctx, f.kind, []byte(content), func(tx *gorm.DB, image []byte, key *string) error {
		at := time.Now().UTC().Truncate(time.Microsecond)
		var row any = &entity.ProfilePhoto{UserID: f.user, Image: image, ObjectKey: key, UpdatedAt: at}
		if f.table == "user_photos" {
			row = &entity.UserPhoto{UserID: f.user, Image: image, ObjectKey: key, Width: 600, Height: 800, UpdatedAt: at}
		}
		return tx.Omit(clause.Associations).Clauses(clause.OnConflict{UpdateAll: true}).Create(row).Error
	})
}

func (f fixture) save(content string) {
	f.t.Helper()
	must(f.t, f.trySave(context.Background(), content))
}

func (f fixture) load() (string, error) {
	b, err := f.s.Load(context.Background(), f.kind, f.user)
	return string(b), err
}

func (f fixture) tidy() {
	f.t.Helper()
	must(f.t, f.s.Tidy(context.Background()))
}

type row struct {
	Image     []byte
	ObjectKey *string
	UpdatedAt time.Time
}

func (f fixture) row() (r row) {
	f.t.Helper()
	must(f.t, f.db.Table(f.table).Where("user_id = ?", f.user).Take(&r).Error)
	return r
}

func (f fixture) expect(objects int, queued int64) {
	f.t.Helper()
	var n int64
	must(f.t, f.db.Table("photo_deletions").Count(&n).Error)
	if len(f.store.Objects) != objects || n != queued {
		f.t.Fatalf("objects %d, queued %d; want %d, %d", len(f.store.Objects), n, objects, queued)
	}
}

func TestPhotoIsOnlyInTheBucket(t *testing.T) {
	forEachKind(t, func(t *testing.T, f fixture) {
		f.save("a")
		r := f.row()
		if r.Image != nil || r.ObjectKey == nil || string(f.store.Objects[*r.ObjectKey]) != "a" {
			t.Fatalf("row %+v", r)
		}
		f.expect(1, 0)
		if strings.Contains(*r.ObjectKey, f.user.String()) {
			t.Fatal("the object name tells whose photo it is")
		}
	})
}

func TestObjectIsDeletedWithItsRow(t *testing.T) {
	for _, table := range []string{"", "users"} {
		forEachKind(t, func(t *testing.T, f fixture) {
			f.save("a")
			q := "DELETE FROM users WHERE id = ?"
			if table == "" {
				q = "DELETE FROM " + f.table + " WHERE user_id = ?"
			}
			must(t, f.db.Exec(q, f.user).Error)
			f.tidy()
			f.expect(0, 0)
		})
	}
}

func TestReplacedObjectIsDeletedOnceTheBucketAnswers(t *testing.T) {
	forEachKind(t, func(t *testing.T, f fixture) {
		f.save("a")
		f.save("b")
		f.store.Down = errors.New("down")
		if f.s.Tidy(context.Background()) == nil {
			t.Fatal("no error")
		}
		f.expect(2, 1)
		f.store.Down = nil
		must(t, f.db.Exec("UPDATE photo_deletions SET due_at = now()").Error)
		f.tidy()
		f.expect(1, 0)
		if got, err := f.load(); err != nil || got != "b" {
			t.Fatalf("%q %v", got, err)
		}
	})
}

func TestUploadWithoutARowIsCleanedUp(t *testing.T) {
	forEachKind(t, func(t *testing.T, f fixture) {
		ctx, cancel := context.WithCancel(context.Background())
		f.store.OnPut = cancel // the request dies between the upload and the row
		if f.trySave(ctx, "a") == nil {
			t.Fatal("saved")
		}
		f.tidy()
		f.expect(1, 1) // it could still be in progress
		must(t, f.db.Exec("UPDATE photo_deletions SET due_at = due_at - interval '1 hour'").Error)
		f.tidy()
		f.expect(0, 0)
	})
}

func TestBucketTroubleIsNotAMissingPhoto(t *testing.T) {
	forEachKind(t, func(t *testing.T, f fixture) {
		f.save("a")
		unavailable := func(name string, err error) {
			t.Helper()
			var failure photo.Failure
			if !errors.As(err, &failure) || failure.Status != 503 {
				t.Fatalf("%s: %v", name, err)
			}
		}
		for name, breakIt := range map[string]func(){
			"down":       func() { f.s.Objects = f.store; f.store.Down = errors.New("down") },
			"gone":       func() { f.s.Objects = phototest.New() },
			"turned off": func() { f.s.Objects = nil },
		} {
			breakIt()
			_, err := f.load()
			unavailable(name, err)
		}
		f.s.Objects, f.store.Down = f.store, errors.New("down")
		unavailable("save", f.trySave(context.Background(), "b"))
		f.store.Down = nil
		if got, err := f.load(); err != nil || got != "a" {
			t.Fatalf("the earlier photo is lost: %q %v", got, err)
		}
	})
}

func TestPhotosMoveOutOfPostgres(t *testing.T) {
	forEachKind(t, func(t *testing.T, f fixture) {
		f.s.Objects = nil
		f.save("a")
		before := f.row()
		f.s.Objects = f.store
		f.tidy()
		f.tidy() // not twice
		after := f.row()
		if after.Image != nil || after.ObjectKey == nil || !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("not moved: %+v", after)
		}
		f.expect(1, 0)
		if got, err := f.load(); err != nil || got != "a" {
			t.Fatalf("%q %v", got, err)
		}
	})
}

func TestMoveLosesToANewUpload(t *testing.T) {
	forEachKind(t, func(t *testing.T, f fixture) {
		f.s.Objects = nil
		f.save("a")
		f.s.Objects = f.store
		f.store.OnPut = func() {
			f.store.OnPut = nil
			f.save("b")
		}
		f.tidy()
		must(t, f.db.Exec("UPDATE photo_deletions SET due_at = now()").Error)
		f.tidy()
		f.expect(1, 0)
		if got, err := f.load(); err != nil || got != "b" {
			t.Fatalf("%q %v", got, err)
		}
	})
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	must(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))))
	return buf.Bytes()
}

func TestProfilePhotoHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, store := range map[string]photo.Store{"postgres": nil, "bucket": phototest.New()} {
		t.Run(name, func(t *testing.T) {
			db := testDB(t)
			as := newUser(t, db)
			other := newUser(t, db)
			app := gin.New()
			photo.Register(app, &photo.Storage{DB: db, Objects: store}, func(ctx *gin.Context) {
				if as != uuid.Nil {
					ctx.Set("user_id", as.String())
				}
			})
			send := func(method, path string, data []byte) *httptest.ResponseRecorder {
				var body bytes.Buffer
				w := multipart.NewWriter(&body)
				if data != nil {
					part, _ := w.CreateFormFile("photo", "foto.png")
					part.Write(data)
				}
				w.Close()
				req := httptest.NewRequest(method, "/api/v1/profile-photo"+path, &body)
				req.Header.Set("Content-Type", w.FormDataContentType())
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				return rec
			}
			expect := func(rec *httptest.ResponseRecorder, status int, code string) {
				t.Helper()
				var out struct{ Error string }
				_ = json.Unmarshal(rec.Body.Bytes(), &out)
				if rec.Code != status || out.Error != code {
					t.Fatalf("got %d %q, want %d %q", rec.Code, out.Error, status, code)
				}
			}
			expect(send("GET", "/image", nil), 404, "photo_not_found")
			expect(send("PUT", "", nil), 400, "photo_missing")
			expect(send("PUT", "", make([]byte, 6<<20)), 413, "photo_too_large")
			expect(send("PUT", "", []byte("not an image")), 422, "photo_format")
			expect(send("PUT", "", pngBytes(t, 400, 400)), 422, "photo_too_small")
			expect(send("PUT", "", pngBytes(t, 600, 800)), 422, "photo_ratio")
			for range 2 { // the second one replaces
				expect(send("PUT", "", pngBytes(t, 700, 700)), 200, "")
			}
			rec := send("GET", "/image", nil)
			img, err := jpeg.Decode(bytes.NewReader(rec.Body.Bytes()))
			if err != nil || rec.Code != 200 || img.Bounds().Dx() != 512 || img.Bounds().Dy() != 512 ||
				rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %v %v", rec.Code, rec.Header(), err)
			}

			me := as
			as = other
			expect(send("GET", "/image", nil), 404, "photo_not_found")
			expect(send("DELETE", "", nil), 200, "")
			as = uuid.Nil
			expect(send("GET", "/image", nil), 401, "unauthorized")
			as = me
			if rec := send("GET", "/image", nil); rec.Code != 200 {
				t.Fatalf("another user's delete reached this photo: %d", rec.Code)
			}
			expect(send("DELETE", "", nil), 200, "")
			expect(send("GET", "/image", nil), 404, "photo_not_found")
		})
	}
}
