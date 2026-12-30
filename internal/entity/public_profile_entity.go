package entity

import (
	"time"

	"github.com/google/uuid"
)

// PublicProfile is the page a user shares with a link. Only what is chosen
// here is shown; new activities stay private until the user adds them.
type PublicProfile struct {
	UserID uuid.UUID `gorm:"type:uuid;primaryKey"`
	// Code is the random part of the link.
	Code          string   `gorm:"size:40;not null;uniqueIndex"`
	Enabled       bool     `gorm:"not null;default:false"`
	Headline      string   `gorm:"size:120;not null;default:''"`
	ShowEducation bool     `gorm:"not null;default:false"`
	ShowLinks     bool     `gorm:"not null;default:false"`
	ShowProof     bool     `gorm:"not null;default:false"`
	ActivityIDs   []string `gorm:"serializer:json;type:jsonb;not null"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (PublicProfile) TableName() string { return "public_profiles" }
