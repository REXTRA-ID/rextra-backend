package photo

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/storage"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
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
	if _, err := b.Get(ctx, "cv-photos/a.jpg"); !errors.Is(err, ErrNoObject) {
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
