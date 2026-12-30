package photo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"rextra-backend/internal/pkg/gcloud"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
)

const callTimeout = 15 * time.Second

var ErrNoObject = errors.New("no such object")

// Store keeps JPEGs under random keys. Deleting a missing one is fine.
type Store interface {
	Put(ctx context.Context, key string, jpeg []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

type bucketStore struct{ bucket *storage.BucketHandle }

func (b bucketStore) Put(ctx context.Context, key string, jpeg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// The condition makes a retry safe, so the client retries by itself.
	w := b.bucket.Object(key).If(storage.Conditions{DoesNotExist: true}).NewWriter(ctx)
	// Only buffered uploads are retried; our JPEGs fit in one chunk.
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
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	r, err := b.bucket.Object(key).NewReader(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, ErrNoObject
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (b bucketStore) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	// Keys are never reused, so repeating a delete is safe.
	err := b.bucket.Object(key).Retryer(storage.WithPolicy(storage.RetryAlways)).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	return err
}

func openBucket(ctx context.Context, name string) (Store, error) {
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
