package cv

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"testing"

	"rextra-backend/internal/modules/photo"
	"rextra-backend/internal/modules/photo/phototest"

	"github.com/google/uuid"
)

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func failureCode(err error) (int, string) {
	var f Failure
	if errors.As(err, &f) {
		return f.Status, f.Code
	}
	return 0, ""
}

func TestPreparePhotoRejects(t *testing.T) {
	var gifBuf bytes.Buffer
	_ = gif.Encode(&gifBuf, image.NewPaletted(image.Rect(0, 0, 600, 800), []color.Color{color.White, color.Black}), nil)
	big := make([]byte, photo.MaxBytes+1)
	copy(big, pngBytes(t, 600, 800))
	cases := []struct {
		name   string
		data   []byte
		status int
		code   string
	}{
		{"too large", big, http.StatusRequestEntityTooLarge, "photo_too_large"},
		{"gif", gifBuf.Bytes(), http.StatusUnprocessableEntity, "photo_format"},
		{"garbage", []byte("not an image at all"), http.StatusUnprocessableEntity, "photo_format"},
		{"truncated png", pngBytes(t, 600, 800)[:200], http.StatusUnprocessableEntity, "photo_format"},
		{"too small", pngBytes(t, 450, 600), http.StatusUnprocessableEntity, "photo_too_small"},
		{"square", pngBytes(t, 800, 800), http.StatusUnprocessableEntity, "photo_ratio"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := photo.Prepare(c.data, photoShape)
			status, code := failureCode(photoFailure(err))
			if status != c.status || code != c.code {
				t.Fatalf("got %d %q (%v), want %d %q", status, code, err, c.status, c.code)
			}
		})
	}
}

func TestPreparePhotoRejectsHugeDimensions(t *testing.T) {
	// A tiny file that claims 30000x40000 pixels must be refused before decoding.
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewGray(image.Rect(0, 0, 3, 4)))
	b := buf.Bytes()
	// IHDR width/height live at bytes 16..23.
	b[16], b[17], b[18], b[19] = 0, 0, 0x75, 0x30 // 30000
	b[20], b[21], b[22], b[23] = 0, 0, 0x9c, 0x40 // 40000
	_, err := photo.Prepare(b, photoShape)
	if _, code := failureCode(photoFailure(err)); code != "photo_format" {
		t.Fatalf("got %v", err)
	}
}

func TestPreparePhotoDownscalesToJPEG(t *testing.T) {
	// Slightly off 3:4 (within 2%) is accepted and comes out exactly 600x800.
	for _, size := range [][2]int{{1200, 1600}, {606, 800}} {
		out, err := photo.Prepare(pngBytes(t, size[0], size[1]), photoShape)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("not a jpeg: %v", err)
		}
		if b := img.Bounds(); b.Dx() != 600 || b.Dy() != 800 {
			t.Fatalf("%v came out as %v", size, b)
		}
	}
}

func inBothStores(t *testing.T, test func(*testing.T, photo.Store)) {
	t.Run("postgres", func(t *testing.T) { test(t, nil) })
	t.Run("bucket", func(t *testing.T) { test(t, phototest.New()) })
}

func TestBucketTroubleIsNotAMissingPhoto(t *testing.T) {
	db := testDB(t)
	f, s, store := newAchiever(t, db, 0, 0), NewService(db, nil), phototest.New()
	s.photos.Objects, store.Down = store, errors.New("down")
	ctx := context.Background()
	_, err := s.SavePhoto(ctx, f.user, pngBytes(t, 600, 800), PhotoChecks{})
	if status, code := failureCode(err); status != 503 || code != "photo_unavailable" {
		t.Fatalf("save: %v", err)
	}
	store.Down = nil
	_, err = s.SavePhoto(ctx, f.user, pngBytes(t, 600, 800), PhotoChecks{})
	must(t, err)
	store.Down = errors.New("down")
	_, err = s.PhotoImage(ctx, f.user)
	if status, code := failureCode(err); status != 503 || code != "photo_unavailable" {
		t.Fatalf("load: %v", err)
	}
}

func TestPhotoSaveReplaceDelete(t *testing.T) { inBothStores(t, testPhotoSaveReplaceDelete) }

func testPhotoSaveReplaceDelete(t *testing.T, store photo.Store) {
	db := testDB(t)
	f := newAchiever(t, db, 0, 0)
	other := newAchiever(t, db, 0, 0)
	s := NewService(db, nil)
	s.photos.Objects = store
	ctx := context.Background()

	info, err := s.PhotoInfo(ctx, f.user)
	if err != nil || info.HasPhoto {
		t.Fatalf("empty: %+v %v", info, err)
	}
	if _, err := s.PhotoImage(ctx, f.user); err == nil {
		t.Fatal("image before upload")
	} else if status, code := failureCode(err); status != 404 || code != "photo_not_found" {
		t.Fatalf("got %d %s", status, code)
	}

	info, err = s.SavePhoto(ctx, f.user, pngBytes(t, 600, 800), PhotoChecks{Formal: true, PlainBackground: false, NotSelfie: true})
	if err != nil || !info.HasPhoto || info.Width != 600 || !info.Checks.Formal || info.Checks.PlainBackground || !info.Checks.NotSelfie {
		t.Fatalf("save: %+v %v", info, err)
	}
	first, err := s.PhotoImage(ctx, f.user)
	if err != nil || len(first) == 0 {
		t.Fatal(err)
	}
	// Replacing keeps one row.
	if _, err = s.SavePhoto(ctx, f.user, pngBytes(t, 900, 1200), PhotoChecks{Formal: true, PlainBackground: true, NotSelfie: true}); err != nil {
		t.Fatal(err)
	}
	var n int64
	db.Table("user_photos").Where("user_id = ?", f.user).Count(&n)
	second, _ := s.PhotoImage(ctx, f.user)
	if n != 1 || bytes.Equal(first, second) {
		t.Fatalf("rows %d, replaced %v", n, !bytes.Equal(first, second))
	}
	// Another user sees nothing of it.
	if info, _ := s.PhotoInfo(ctx, other.user); info.HasPhoto {
		t.Fatal("other user sees a photo")
	}
	// A rejected upload leaves the stored photo as it was.
	if _, err := s.SavePhoto(ctx, f.user, pngBytes(t, 800, 800), PhotoChecks{}); err == nil {
		t.Fatal("square accepted")
	}
	if kept, _ := s.PhotoImage(ctx, f.user); !bytes.Equal(kept, second) {
		t.Fatal("rejected upload changed the photo")
	}
	if err := s.DeletePhoto(ctx, f.user); err != nil {
		t.Fatal(err)
	}
	if info, _ := s.PhotoInfo(ctx, f.user); info.HasPhoto {
		t.Fatal("still there after delete")
	}
	if err := s.DeletePhoto(ctx, uuid.New()); err != nil {
		t.Fatalf("deleting nothing: %v", err)
	}
}
