package cv

import (
	"bytes"
	"context"
	"errors"
	"image"
	imgdraw "image/draw"
	"image/jpeg"
	_ "image/png" // registers the PNG decoder
	"math"
	"net/http"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Photo rules from spec 5.2.
const (
	MaxPhotoBytes  = 5 << 20
	PhotoWidth     = 600
	PhotoHeight    = 800
	maxPhotoPixels = 40_000_000 // refuse before decoding anything larger
	ratioTolerance = 0.02
)

type PhotoChecks struct {
	Formal          bool `json:"formal"`
	PlainBackground bool `json:"plain_background"`
	NotSelfie       bool `json:"not_selfie"`
}

type PhotoInfo struct {
	HasPhoto  bool        `json:"has_photo"`
	Width     int         `json:"width,omitempty"`
	Height    int         `json:"height,omitempty"`
	Checks    PhotoChecks `json:"checks"`
	UpdatedAt *time.Time  `json:"updated_at,omitempty"`
}

func photoFailure(status int, code, message string) Failure {
	return Failure{Status: status, Code: code, Message: message}
}

var errPhotoFormat = photoFailure(http.StatusUnprocessableEntity, "photo_format", "Foto harus berformat JPG atau PNG.")

// PreparePhoto checks an uploaded photo and returns it as a 600x800 JPEG.
// Re-encoding drops EXIF data such as the GPS location.
func PreparePhoto(data []byte) ([]byte, int, int, error) {
	if len(data) > MaxPhotoBytes {
		return nil, 0, 0, photoFailure(http.StatusRequestEntityTooLarge, "photo_too_large", "Ukuran foto maksimal 5 MB.")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width*cfg.Height > maxPhotoPixels || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, 0, 0, errPhotoFormat
	}
	if cfg.Width < PhotoWidth || cfg.Height < PhotoHeight {
		return nil, 0, 0, photoFailure(http.StatusUnprocessableEntity, "photo_too_small", "Resolusi foto minimal 600×800 piksel.")
	}
	if math.Abs(float64(cfg.Width)/float64(cfg.Height)-0.75) > ratioTolerance {
		return nil, 0, 0, photoFailure(http.StatusUnprocessableEntity, "photo_ratio", "Foto harus dipotong dengan rasio 3:4.")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, errPhotoFormat
	}
	out := downscale(src, PhotoWidth, PhotoHeight)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 88}); err != nil {
		return nil, 0, 0, errPhotoFormat
	}
	return buf.Bytes(), PhotoWidth, PhotoHeight, nil
}

// downscale resizes by averaging the source pixels that fall in each target
// pixel (area average), which keeps faces smooth without extra libraries.
func downscale(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	imgdraw.Draw(rgba, rgba.Bounds(), src, b.Min, imgdraw.Src)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := b.Dx(), b.Dy()
	for y := 0; y < h; y++ {
		y0, y1 := y*sh/h, (y+1)*sh/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := x*sw/w, (x+1)*sw/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, n uint32
			for yy := y0; yy < y1; yy++ {
				i := rgba.PixOffset(x0, yy)
				for xx := x0; xx < x1; xx++ {
					r += uint32(rgba.Pix[i])
					g += uint32(rgba.Pix[i+1])
					bl += uint32(rgba.Pix[i+2])
					n++
					i += 4
				}
			}
			o := out.PixOffset(x, y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return out
}

func (s *Service) SavePhoto(ctx context.Context, userID uuid.UUID, data []byte, checks PhotoChecks) (PhotoInfo, error) {
	img, w, h, err := PreparePhoto(data)
	if err != nil {
		return PhotoInfo{}, err
	}
	row := entity.UserPhoto{UserID: userID, Image: img, Width: w, Height: h,
		Formal: checks.Formal, PlainBackground: checks.PlainBackground, NotSelfie: checks.NotSelfie, UpdatedAt: s.now()}
	if s.photos != nil {
		key, err := s.uploadPhoto(ctx, img)
		if err != nil {
			return PhotoInfo{}, err
		}
		row.Image, row.ObjectKey = nil, &key
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Omit(clause.Associations).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"image", "object_key", "width", "height", "formal", "plain_background", "not_selfie", "updated_at"}),
		}).Create(&row).Error
		if err != nil || row.ObjectKey == nil {
			return err
		}
		return keepPhoto(tx, *row.ObjectKey)
	})
	if err != nil {
		return PhotoInfo{}, dbFailure(err)
	}
	return infoOf(row), nil
}

func infoOf(p entity.UserPhoto) PhotoInfo {
	at := p.UpdatedAt
	return PhotoInfo{HasPhoto: true, Width: p.Width, Height: p.Height, UpdatedAt: &at,
		Checks: PhotoChecks{Formal: p.Formal, PlainBackground: p.PlainBackground, NotSelfie: p.NotSelfie}}
}

func (s *Service) PhotoInfo(ctx context.Context, userID uuid.UUID) (PhotoInfo, error) {
	var p entity.UserPhoto
	err := s.db.WithContext(ctx).Omit("image").Where("user_id = ?", userID).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return PhotoInfo{}, nil
	}
	if err != nil {
		return PhotoInfo{}, dbFailure(err)
	}
	return infoOf(p), nil
}

// PhotoImage returns the stored JPEG, or 404 photo_not_found.
func (s *Service) PhotoImage(ctx context.Context, userID uuid.UUID) ([]byte, error) {
	last := ""
	for {
		var p entity.UserPhoto
		err := s.db.WithContext(ctx).Select("image", "object_key").Where("user_id = ?", userID).First(&p).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, photoFailure(http.StatusNotFound, "photo_not_found", "Belum ada foto untuk CV Profesional.")
		}
		if err != nil {
			return nil, dbFailure(err)
		}
		if p.ObjectKey == nil {
			return p.Image, nil
		}
		if s.photos == nil {
			return nil, photoStorageFailure(errors.New("PHOTO_BUCKET is off but this photo is in Cloud Storage"))
		}
		img, err := s.photos.Get(ctx, *p.ObjectKey)
		if err == nil {
			return img, nil
		}
		// Replaced between the two reads: the row now names another object.
		if !errors.Is(err, errNoObject) || last == *p.ObjectKey {
			return nil, photoStorageFailure(err)
		}
		last = *p.ObjectKey
	}
}

func (s *Service) DeletePhoto(ctx context.Context, userID uuid.UUID) error {
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&entity.UserPhoto{}).Error; err != nil {
		return dbFailure(err)
	}
	return nil
}
