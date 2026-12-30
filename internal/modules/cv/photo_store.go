package cv

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/pkg/gcloud"

	"cloud.google.com/go/storage"
	"github.com/google/uuid"
	"google.golang.org/api/googleapi"
	"gorm.io/gorm"
)

const (
	photoCallTimeout = 15 * time.Second
	photoPollEvery   = 15 * time.Second
	// photoUploadGrace is how long an upload may stay without a row naming it.
	photoUploadGrace = time.Hour
	photoRetryAfter  = 5 * time.Minute
	photoBatch       = 50
)

var errNoObject = errors.New("no such object")

// photoStore keeps JPEGs under random keys. Deleting a missing one is fine.
type photoStore interface {
	Put(ctx context.Context, key string, jpeg []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

type bucketStore struct{ bucket *storage.BucketHandle }

func (b bucketStore) Put(ctx context.Context, key string, jpeg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, photoCallTimeout)
	defer cancel()
	// The condition makes a retry safe, so the client retries by itself.
	w := b.bucket.Object(key).If(storage.Conditions{DoesNotExist: true}).NewWriter(ctx)
	// Only buffered uploads are retried; a 600x800 JPEG fits in one chunk.
	w.ContentType, w.CacheControl, w.ChunkSize = "image/jpeg", "private, no-store", 1<<20
	_, err := w.Write(jpeg)
	if closeErr := w.Close(); err == nil {
		err = closeErr
	}
	var api *googleapi.Error
	if errors.As(err, &api) && api.Code == http.StatusPreconditionFailed {
		return nil // The key is random: an earlier try got through.
	}
	return err
}

func (b bucketStore) Get(ctx context.Context, key string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, photoCallTimeout)
	defer cancel()
	r, err := b.bucket.Object(key).NewReader(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, errNoObject
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (b bucketStore) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, photoCallTimeout)
	defer cancel()
	// Keys are never reused, so repeating a delete is safe.
	err := b.bucket.Object(key).Retryer(storage.WithPolicy(storage.RetryAlways)).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	return err
}

func openBucket(ctx context.Context, name string) (photoStore, error) {
	app, err := gcloud.App(ctx, "", "PHOTO_SERVICE_ACCOUNT_KEY", "FIRESTORE_SERVICE_ACCOUNT_KEY")
	if err != nil {
		return nil, err
	}
	client, err := app.Storage(ctx)
	if err != nil {
		return nil, err
	}
	bucket, err := client.Bucket(name)
	if err != nil {
		return nil, err
	}
	return bucketStore{bucket}, nil
}

// startPhotoStorage uses the bucket when PHOTO_BUCKET is set. A wrong
// configuration never stops the server: new photos then stay in PostgreSQL
// and move once it is fixed.
func (s *Service) startPhotoStorage(ctx context.Context) {
	name := os.Getenv("PHOTO_BUCKET")
	if name == "" {
		log.Println("[PHOTO] in PostgreSQL: PHOTO_BUCKET not set")
		return
	}
	store, err := openBucket(ctx, name)
	if err != nil {
		log.Printf("[PHOTO] in PostgreSQL: %v", err)
		return
	}
	s.photos = store
	log.Printf("[PHOTO] in bucket %s", name)
	go func() {
		for ctx.Err() == nil {
			wait := photoPollEvery
			if err := s.tidyPhotos(ctx); err != nil && ctx.Err() == nil {
				log.Printf("[PHOTO] %v", err)
				wait = photoRetryAfter
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
		}
	}()
}

func photoStorageFailure(err error) Failure {
	log.Printf("[PHOTO] %v", err)
	return photoFailure(http.StatusServiceUnavailable, "photo_unavailable", "Foto sedang tidak bisa dimuat atau disimpan. Coba lagi sebentar lagi.")
}

// uploadPhoto stores jpeg under a new key. The key is queued for deletion
// first and only keepPhoto takes it out, so an upload whose row is never
// saved does not stay behind.
func (s *Service) uploadPhoto(ctx context.Context, jpeg []byte) (string, error) {
	key := "cv-photos/" + uuid.NewString() + ".jpg"
	if err := s.db.WithContext(ctx).Exec("INSERT INTO photo_deletions (object_key, due_at) VALUES (?, now() + make_interval(secs => ?))",
		key, photoUploadGrace.Seconds()).Error; err != nil {
		return "", dbFailure(err)
	}
	if err := s.photos.Put(ctx, key, jpeg); err != nil {
		return "", photoStorageFailure(err)
	}
	return key, nil
}

// keepPhoto belongs in the transaction that saves the row naming key.
func keepPhoto(tx *gorm.DB, key string) error {
	res := tx.Exec("DELETE FROM photo_deletions WHERE object_key = ?", key)
	if res.Error == nil && res.RowsAffected == 0 {
		return errors.New("the uploaded photo was already cleaned up")
	}
	return res.Error
}

// tidyPhotos deletes objects no row names any more and moves photos that are
// still in PostgreSQL. Servers may run it side by side.
func (s *Service) tidyPhotos(ctx context.Context) error {
	return errors.Join(s.deletePhotos(ctx), s.movePhotos(ctx))
}

func (s *Service) deletePhotos(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	var keys []string
	if err := db.Raw("SELECT object_key FROM photo_deletions WHERE due_at <= now() ORDER BY due_at LIMIT ?", photoBatch).Scan(&keys).Error; err != nil {
		return err
	}
	var failed error
	for _, key := range keys {
		q, args := "DELETE FROM photo_deletions WHERE object_key = ?", []any{key}
		if err := s.photos.Delete(ctx, key); err != nil {
			failed = err
			q, args = "UPDATE photo_deletions SET due_at = now() + make_interval(secs => ?) WHERE object_key = ?", []any{photoRetryAfter.Seconds(), key}
		}
		if err := db.Exec(q, args...).Error; err != nil {
			return err
		}
	}
	return failed
}

func (s *Service) movePhotos(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	var rows []entity.UserPhoto
	if err := db.Select("user_id", "image", "updated_at").Where("object_key IS NULL AND image IS NOT NULL").
		Order("updated_at").Limit(photoBatch).Find(&rows).Error; err != nil {
		return err
	}
	for _, p := range rows {
		key, err := s.uploadPhoto(ctx, p.Image)
		if err != nil {
			return err
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			// Not when the user replaced or deleted the photo meanwhile; the
			// upload then stays queued for deletion.
			res := tx.Exec("UPDATE user_photos SET object_key = ?, image = NULL WHERE user_id = ? AND object_key IS NULL AND updated_at = ?", key, p.UserID, p.UpdatedAt)
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			return keepPhoto(tx, key)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
