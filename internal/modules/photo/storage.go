// Package photo keeps users' photos private: in a Cloud Storage bucket under
// random names, or in PostgreSQL when no bucket is configured. It also serves
// the profile photo.
package photo

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	pollEvery = 15 * time.Second
	// uploadGrace is how long an upload may stay without a row naming it.
	uploadGrace = time.Hour
	retryAfter  = 5 * time.Minute
	batch       = 50
)

// Kind is one sort of photo. Its table has user_id, image, object_key and
// updated_at, and the triggers of migrations.AddPhotoDeletions.
type Kind struct{ table, prefix string }

var (
	CV      = Kind{"user_photos", "cv-photos/"}
	Profile = Kind{"profile_photos", "profile-photos/"}

	kinds = []Kind{CV, Profile}
)

type Storage struct {
	DB      *gorm.DB
	Objects Store // nil keeps photos in PostgreSQL
}

// Start uses the bucket when PHOTO_BUCKET is set, and then also deletes and
// moves photos in the background. A wrong configuration never stops the
// server: new photos then stay in PostgreSQL and move once it is fixed.
func Start(ctx context.Context, db *gorm.DB) *Storage {
	s := &Storage{DB: db}
	name := os.Getenv("PHOTO_BUCKET")
	if name == "" {
		log.Println("[PHOTO] in PostgreSQL: PHOTO_BUCKET not set")
		return s
	}
	store, err := openBucket(ctx, name)
	if err != nil {
		log.Printf("[PHOTO] in PostgreSQL: %v", err)
		return s
	}
	s.Objects = store
	log.Printf("[PHOTO] in bucket %s", name)
	go func() {
		for ctx.Err() == nil {
			wait := pollEvery
			if err := s.Tidy(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[PHOTO] %v", err)
				wait = retryAfter
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
		}
	}()
	return s
}

func unavailable(err error) Failure {
	log.Printf("[PHOTO] %v", err)
	return Failure{http.StatusServiceUnavailable, "photo_unavailable", "Foto sedang tidak bisa dimuat atau disimpan. Coba lagi sebentar lagi."}
}

// Save stores jpeg. write saves the row with either image or key, whichever
// is not nil.
func (s *Storage) Save(ctx context.Context, kind Kind, jpeg []byte, write func(tx *gorm.DB, image []byte, key *string) error) error {
	db := s.DB.WithContext(ctx)
	if s.Objects == nil {
		return write(db, jpeg, nil)
	}
	key, err := s.upload(ctx, kind, jpeg)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := write(tx, nil, &key); err != nil {
			return err
		}
		return keep(tx, key)
	})
}

// Load returns the user's JPEG, or gorm.ErrRecordNotFound.
func (s *Storage) Load(ctx context.Context, kind Kind, userID uuid.UUID) ([]byte, error) {
	last := ""
	for {
		var p struct {
			Image     []byte
			ObjectKey *string
		}
		if err := s.DB.WithContext(ctx).Table(kind.table).Select("image", "object_key").Where("user_id = ?", userID).Take(&p).Error; err != nil {
			return nil, err
		}
		if p.ObjectKey == nil {
			return p.Image, nil
		}
		if s.Objects == nil {
			return nil, unavailable(errors.New("PHOTO_BUCKET is off but this photo is in Cloud Storage"))
		}
		img, err := s.Objects.Get(ctx, *p.ObjectKey)
		if err == nil {
			return img, nil
		}
		// Replaced between the two reads: the row now names another object.
		if !errors.Is(err, ErrNoObject) || last == *p.ObjectKey {
			return nil, unavailable(err)
		}
		last = *p.ObjectKey
	}
}

// upload stores jpeg under a new key. The key is queued for deletion first
// and only keep takes it out, so an upload whose row is never saved does not
// stay behind.
func (s *Storage) upload(ctx context.Context, kind Kind, jpeg []byte) (string, error) {
	key := kind.prefix + uuid.NewString() + ".jpg"
	if err := s.DB.WithContext(ctx).Exec("INSERT INTO photo_deletions (object_key, due_at) VALUES (?, now() + make_interval(secs => ?))",
		key, uploadGrace.Seconds()).Error; err != nil {
		return "", err
	}
	if err := s.Objects.Put(ctx, key, jpeg); err != nil {
		return "", unavailable(err)
	}
	return key, nil
}

// keep belongs in the transaction that saves the row naming key.
func keep(tx *gorm.DB, key string) error {
	res := tx.Exec("DELETE FROM photo_deletions WHERE object_key = ?", key)
	if res.Error == nil && res.RowsAffected == 0 {
		return errors.New("the uploaded photo was already cleaned up")
	}
	return res.Error
}

// Tidy deletes objects no row names any more and moves photos that are still
// in PostgreSQL. Servers may run it side by side.
func (s *Storage) Tidy(ctx context.Context) error {
	err := s.deleteQueued(ctx)
	for _, k := range kinds {
		err = errors.Join(err, s.move(ctx, k))
	}
	return err
}

func (s *Storage) deleteQueued(ctx context.Context) error {
	db := s.DB.WithContext(ctx)
	var keys []string
	if err := db.Raw("SELECT object_key FROM photo_deletions WHERE due_at <= now() ORDER BY due_at LIMIT ?", batch).Scan(&keys).Error; err != nil {
		return err
	}
	var failed error
	for _, key := range keys {
		q, args := "DELETE FROM photo_deletions WHERE object_key = ?", []any{key}
		if err := s.Objects.Delete(ctx, key); err != nil {
			failed = err
			q, args = "UPDATE photo_deletions SET due_at = now() + make_interval(secs => ?) WHERE object_key = ?", []any{retryAfter.Seconds(), key}
		}
		if err := db.Exec(q, args...).Error; err != nil {
			return err
		}
	}
	return failed
}

func (s *Storage) move(ctx context.Context, kind Kind) error {
	db := s.DB.WithContext(ctx)
	var rows []struct {
		UserID    uuid.UUID
		Image     []byte
		UpdatedAt time.Time
	}
	if err := db.Table(kind.table).Select("user_id", "image", "updated_at").Where("object_key IS NULL AND image IS NOT NULL").
		Order("updated_at").Limit(batch).Find(&rows).Error; err != nil {
		return err
	}
	for _, p := range rows {
		key, err := s.upload(ctx, kind, p.Image)
		if err != nil {
			return err
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			// Not when the user replaced or deleted the photo meanwhile; the
			// upload then stays queued for deletion.
			res := tx.Exec("UPDATE "+kind.table+" SET object_key = ?, image = NULL WHERE user_id = ? AND object_key IS NULL AND updated_at = ?", key, p.UserID, p.UpdatedAt)
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			return keep(tx, key)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
