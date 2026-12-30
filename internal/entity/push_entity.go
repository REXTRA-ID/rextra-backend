package entity

import (
	"time"

	"github.com/google/uuid"
)

// PushDevice is a phone whose owner turned notifications on. A token belongs
// to one account at a time: the last one that logged in on that phone.
type PushDevice struct {
	Token     string `gorm:"primaryKey"`
	UserID    uuid.UUID
	ProjectID string
	Platform  string
	CreatedAt time.Time
}

func (PushDevice) TableName() string { return "push_devices" }
