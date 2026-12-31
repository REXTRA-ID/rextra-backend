package entity

import (
	"time"

	"github.com/google/uuid"
)

const (
	AIReportOpen     = "open"
	AIReportResolved = "resolved"
)

// AIReport is a user's complaint about something the AI wrote. The admin list
// does not say who reported it.
type AIReport struct {
	ID         uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey"`
	UserID     uuid.UUID  `json:"-"`
	Feature    string     `json:"feature"`
	Reference  string     `json:"reference"`
	Reason     string     `json:"reason"`
	Note       string     `json:"note"`
	Content    string     `json:"content"`
	Status     string     `json:"status"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

func (AIReport) TableName() string { return "ai_reports" }
