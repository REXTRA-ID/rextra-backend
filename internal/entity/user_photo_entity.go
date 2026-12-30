package entity

import (
	"time"

	"github.com/google/uuid"
)

// UserPhoto is the photo for the CV Profesional: one per user, stored as a
// re-encoded 600x800 JPEG (no EXIF) and served only to its owner. The JPEG is
// in Cloud Storage under ObjectKey, or in Image when no bucket is configured.
// The checklist answers are the user's own, kept to warn again later.
type UserPhoto struct {
	UserID          uuid.UUID `json:"-" gorm:"type:uuid;primaryKey"`
	Image           []byte    `json:"-" gorm:"type:bytea"`
	ObjectKey       *string   `json:"-" gorm:"type:text"`
	Width           int       `json:"width" gorm:"not null"`
	Height          int       `json:"height" gorm:"not null"`
	Formal          bool      `json:"formal" gorm:"not null;default:false"`
	PlainBackground bool      `json:"plain_background" gorm:"not null;default:false"`
	NotSelfie       bool      `json:"not_selfie" gorm:"not null;default:false"`
	UpdatedAt       time.Time `json:"updated_at"`

	User User `json:"-" gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

func (UserPhoto) TableName() string { return "user_photos" }
