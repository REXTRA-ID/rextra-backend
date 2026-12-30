package entity

import (
	"time"

	"github.com/google/uuid"
)

// ProfilePhoto is the user's profile photo: one 512x512 JPEG (no EXIF), served
// only to its owner. It is not the CV photo (UserPhoto). The JPEG is in Cloud
// Storage under ObjectKey, or in Image when no bucket is configured.
type ProfilePhoto struct {
	UserID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	Image     []byte    `gorm:"type:bytea"`
	ObjectKey *string   `gorm:"type:text"`
	UpdatedAt time.Time

	User User `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

func (ProfilePhoto) TableName() string { return "profile_photos" }
