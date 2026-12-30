package cv

import (
	"context"
	"errors"
	"net/http"
	"time"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/photo"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// photoShape follows the photo rules of spec 5.2.
var photoShape = photo.Shape{
	Width: 600, Height: 800,
	TooSmall: "Resolusi foto minimal 600×800 piksel.",
	Ratio:    "Foto harus dipotong dengan rasio 3:4.",
}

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

// photoFailure turns an error of the photo package into one of this module.
func photoFailure(err error) error {
	var f photo.Failure
	if errors.As(err, &f) {
		return Failure{Status: f.Status, Code: f.Code, Message: f.Message}
	}
	return dbFailure(err)
}

func (s *Service) SavePhoto(ctx context.Context, userID uuid.UUID, data []byte, checks PhotoChecks) (PhotoInfo, error) {
	img, err := photo.Prepare(data, photoShape)
	if err != nil {
		return PhotoInfo{}, photoFailure(err)
	}
	row := entity.UserPhoto{UserID: userID, Width: photoShape.Width, Height: photoShape.Height,
		Formal: checks.Formal, PlainBackground: checks.PlainBackground, NotSelfie: checks.NotSelfie, UpdatedAt: s.now()}
	err = s.photos.Save(ctx, photo.CV, img, func(tx *gorm.DB, image []byte, key *string) error {
		row.Image, row.ObjectKey = image, key
		return tx.Omit(clause.Associations).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"image", "object_key", "width", "height", "formal", "plain_background", "not_selfie", "updated_at"}),
		}).Create(&row).Error
	})
	if err != nil {
		return PhotoInfo{}, photoFailure(err)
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
	img, err := s.photos.Load(ctx, photo.CV, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Failure{Status: http.StatusNotFound, Code: "photo_not_found", Message: "Belum ada foto untuk CV Profesional."}
	}
	if err != nil {
		return nil, photoFailure(err)
	}
	return img, nil
}

func (s *Service) DeletePhoto(ctx context.Context, userID uuid.UUID) error {
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&entity.UserPhoto{}).Error; err != nil {
		return dbFailure(err)
	}
	return nil
}
