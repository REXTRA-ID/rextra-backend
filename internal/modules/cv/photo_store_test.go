package cv

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rextra-backend/internal/entity"

	"cloud.google.com/go/storage"
	"gorm.io/gorm"
)

type memStore struct {
	objects map[string][]byte
	down    error
	onPut   func()
}

func newMemStore() *memStore { return &memStore{objects: map[string][]byte{}} }

func (m *memStore) Put(_ context.Context, key string, b []byte) error {
	if m.down != nil {
		return m.down
	}
	m.objects[key] = b
	if m.onPut != nil {
		m.onPut()
	}
	return nil
}

func (m *memStore) Get(_ context.Context, key string) ([]byte, error) {
	if m.down != nil {
		return nil, m.down
	}
	if b, ok := m.objects[key]; ok {
		return b, nil
	}
	return nil, errNoObject
}

func (m *memStore) Delete(_ context.Context, key string) error {
	if m.down != nil {
		return m.down
	}
	delete(m.objects, key)
	return nil
}

func inBothStores(t *testing.T, test func(*testing.T, photoStore)) {
	t.Run("postgres", func(t *testing.T) { test(t, nil) })
	t.Run("bucket", func(t *testing.T) { test(t, newMemStore()) })
}

// photoFixture starts without photos or queued deletions of other tests.
func photoFixture(t *testing.T) (*gorm.DB, fixture, *Service, *memStore) {
	t.Helper()
	db := testDB(t)
	must(t, db.Exec("DELETE FROM user_photos").Error)
	must(t, db.Exec("DELETE FROM photo_deletions").Error)
	f, store, s := newAchiever(t, db, 0, 0), newMemStore(), NewService(db, nil)
	s.photos = store
	return db, f, s, store
}

func stored(t *testing.T, db *gorm.DB, f fixture) entity.UserPhoto {
	t.Helper()
	var p entity.UserPhoto
	must(t, db.Where("user_id = ?", f.user).Take(&p).Error)
	return p
}

func save(t *testing.T, s *Service, f fixture, w, h int) {
	t.Helper()
	_, err := s.SavePhoto(context.Background(), f.user, pngBytes(t, w, h), PhotoChecks{})
	must(t, err)
}

func queued(t *testing.T, db *gorm.DB) (n int64) {
	t.Helper()
	must(t, db.Table("photo_deletions").Count(&n).Error)
	return n
}

func TestPhotoIsOnlyInTheBucket(t *testing.T) {
	db, f, s, store := photoFixture(t)
	save(t, s, f, 600, 800)
	p := stored(t, db, f)
	if p.Image != nil || p.ObjectKey == nil || len(store.objects[*p.ObjectKey]) == 0 || queued(t, db) != 0 {
		t.Fatalf("row %v, objects %d, queued %d", p.ObjectKey, len(store.objects), queued(t, db))
	}
	if strings.Contains(*p.ObjectKey, f.user.String()) {
		t.Fatal("the object name tells whose photo it is")
	}
}

func TestObjectIsDeletedWithItsRow(t *testing.T) {
	ctx := context.Background()
	for name, drop := range map[string]func(*gorm.DB, fixture, *Service) error{
		"photo deleted": func(_ *gorm.DB, f fixture, s *Service) error { return s.DeletePhoto(ctx, f.user) },
		"account deleted": func(db *gorm.DB, f fixture, _ *Service) error {
			for _, q := range []string{"token_wallet", "user_links", "portfolio_activities", "portfolio_semesters", "personas"} {
				if err := db.Exec("DELETE FROM "+q+" WHERE user_id = ?", f.user).Error; err != nil {
					return err
				}
			}
			return db.Exec("DELETE FROM users WHERE id = ?", f.user).Error
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, f, s, store := photoFixture(t)
			save(t, s, f, 600, 800)
			must(t, drop(db, f, s))
			must(t, s.tidyPhotos(ctx))
			if len(store.objects) != 0 || queued(t, db) != 0 {
				t.Fatalf("objects %d, queued %d", len(store.objects), queued(t, db))
			}
		})
	}
}

func TestReplacedObjectIsDeletedOnceTheBucketAnswers(t *testing.T) {
	db, f, s, store := photoFixture(t)
	ctx := context.Background()
	save(t, s, f, 600, 800)
	save(t, s, f, 900, 1200)
	store.down = errors.New("down")
	if s.tidyPhotos(ctx) == nil || queued(t, db) != 1 {
		t.Fatal("a failed delete must stay queued")
	}
	store.down = nil
	must(t, db.Exec("UPDATE photo_deletions SET due_at = now()").Error)
	must(t, s.tidyPhotos(ctx))
	if _, ok := store.objects[*stored(t, db, f).ObjectKey]; !ok || len(store.objects) != 1 || queued(t, db) != 0 {
		t.Fatalf("objects %d, queued %d", len(store.objects), queued(t, db))
	}
}

func TestUploadWithoutARowIsCleanedUp(t *testing.T) {
	db, f, s, store := photoFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	store.onPut = cancel // the request dies between the upload and the row
	if _, err := s.SavePhoto(ctx, f.user, pngBytes(t, 600, 800), PhotoChecks{}); err == nil {
		t.Fatal("saved")
	}
	must(t, s.tidyPhotos(context.Background()))
	if len(store.objects) != 1 {
		t.Fatal("an upload in progress was deleted")
	}
	must(t, db.Exec("UPDATE photo_deletions SET due_at = due_at - interval '1 hour'").Error)
	must(t, s.tidyPhotos(context.Background()))
	if len(store.objects) != 0 || queued(t, db) != 0 {
		t.Fatalf("objects %d, queued %d", len(store.objects), queued(t, db))
	}
}

func TestBucketTroubleIsNotAMissingPhoto(t *testing.T) {
	_, f, s, store := photoFixture(t)
	save(t, s, f, 600, 800)
	ctx := context.Background()
	for name, breakIt := range map[string]func(){
		"down":       func() { s.photos = store; store.down = errors.New("down") },
		"gone":       func() { s.photos = newMemStore() },
		"turned off": func() { s.photos = nil },
	} {
		breakIt()
		if _, err := s.PhotoImage(ctx, f.user); err == nil {
			t.Fatalf("%s: got a photo", name)
		} else if status, code := failureCode(err); status != 503 || code != "photo_unavailable" {
			t.Fatalf("%s: %d %s", name, status, code)
		}
	}
	s.photos, store.down = store, errors.New("down")
	_, err := s.SavePhoto(ctx, f.user, pngBytes(t, 900, 1200), PhotoChecks{})
	if status, _ := failureCode(err); status != 503 {
		t.Fatalf("save while down: %v", err)
	}
	store.down = nil
	if img, err := s.PhotoImage(ctx, f.user); err != nil || len(img) == 0 {
		t.Fatalf("the earlier photo is lost: %v", err)
	}
}

func TestPhotosMoveOutOfPostgres(t *testing.T) {
	db, f, s, store := photoFixture(t)
	ctx := context.Background()
	s.photos = nil
	save(t, s, f, 600, 800)
	before := stored(t, db, f)
	s.photos = store
	must(t, s.tidyPhotos(ctx))
	after := stored(t, db, f)
	if after.Image != nil || after.ObjectKey == nil || !after.UpdatedAt.Equal(before.UpdatedAt) || queued(t, db) != 0 {
		t.Fatalf("not moved: %v, queued %d", after.ObjectKey, queued(t, db))
	}
	if img, err := s.PhotoImage(ctx, f.user); err != nil || !bytes.Equal(img, before.Image) {
		t.Fatalf("changed on the way: %v", err)
	}
	must(t, s.tidyPhotos(ctx))
	if len(store.objects) != 1 {
		t.Fatalf("moved twice: %d objects", len(store.objects))
	}
}

func TestMoveLosesToANewUpload(t *testing.T) {
	db, f, s, store := photoFixture(t)
	ctx := context.Background()
	s.photos = nil
	save(t, s, f, 600, 800)
	s.photos = store
	store.onPut = func() {
		store.onPut = nil
		save(t, s, f, 900, 1200)
	}
	must(t, s.tidyPhotos(ctx))
	newest := *stored(t, db, f).ObjectKey
	must(t, db.Exec("UPDATE photo_deletions SET due_at = now()").Error)
	must(t, s.tidyPhotos(ctx))
	if _, ok := store.objects[newest]; !ok || len(store.objects) != 1 || newest != *stored(t, db, f).ObjectKey {
		t.Fatalf("objects %d", len(store.objects))
	}
}

// The real client against a small imitation of the Cloud Storage HTTP API.
func TestBucketStore(t *testing.T) {
	objects := map[string]string{}
	var uploads int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		_, found := objects[name]
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/upload/"):
			uploads++
			body, _ := io.ReadAll(r.Body)
			if r.URL.Query().Get("ifGenerationMatch") != "0" || !strings.Contains(string(body), "image/jpeg") {
				t.Errorf("upload %s: %s", r.URL, body)
			}
			w.Header().Set("Content-Type", "application/json")
			if _, again := objects["a.jpg"]; again {
				w.WriteHeader(http.StatusPreconditionFailed)
				io.WriteString(w, `{"error":{"code":412,"message":"exists"}}`)
				return
			}
			objects["a.jpg"] = "JPEG"
			if uploads == 1 { // stored, but the answer got lost
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			io.WriteString(w, `{"name":"cv-photos/a.jpg","bucket":"b"}`)
		case !found:
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodDelete:
			delete(objects, name)
			w.WriteHeader(http.StatusNoContent)
		default:
			io.WriteString(w, objects[name])
		}
	}))
	defer server.Close()
	t.Setenv("STORAGE_EMULATOR_HOST", server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := storage.NewClient(ctx)
	must(t, err)
	defer client.Close()
	b := bucketStore{client.Bucket("b")}
	if _, err := b.Get(ctx, "cv-photos/a.jpg"); !errors.Is(err, errNoObject) {
		t.Fatalf("missing object: %v", err)
	}
	must(t, b.Put(ctx, "cv-photos/a.jpg", []byte("JPEG")))
	if got, err := b.Get(ctx, "cv-photos/a.jpg"); err != nil || string(got) != "JPEG" || uploads != 2 {
		t.Fatalf("%q %v, uploads %d", got, err, uploads)
	}
	must(t, b.Delete(ctx, "cv-photos/a.jpg"))
	must(t, b.Delete(ctx, "cv-photos/a.jpg"))
	if len(objects) != 0 {
		t.Fatal("not deleted")
	}
}
