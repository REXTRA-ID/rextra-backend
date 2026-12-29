package entity

import (
	"time"

	"github.com/google/uuid"
)

// UserLink is a professional link on the user's profile (GitHub, LinkedIn,
// portfolio site, ...), reused by every CV the user makes.
type UserLink struct {
	ID        uuid.UUID `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID    uuid.UUID `json:"user_id" gorm:"type:uuid;not null;uniqueIndex:idx_user_link_platform"`
	Platform  string    `json:"platform" gorm:"size:20;not null;uniqueIndex:idx_user_link_platform"`
	URL       string    `json:"url" gorm:"size:500;not null"`
	Position  int       `json:"position" gorm:"not null;default:0"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User User `json:"-" gorm:"foreignKey:UserID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}
