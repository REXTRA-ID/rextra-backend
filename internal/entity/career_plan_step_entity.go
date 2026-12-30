package entity

import (
	"time"

	"github.com/google/uuid"
)

// CareerPlanStep is one thing the user wants to finish for a Rencana Karier,
// by the end of TargetMonth (stored as day 1).
type CareerPlanStep struct {
	ID     uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	PlanID uuid.UUID `gorm:"type:uuid;not null;index"`
	UserID uuid.UUID `gorm:"type:uuid;not null;index"`
	Title  string    `gorm:"size:120;not null"`
	// Skill is the profession skill this step builds, empty for other steps.
	Skill       string    `gorm:"size:100;not null;default:''"`
	TargetMonth time.Time `gorm:"type:date;not null"`
	DoneAt      *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (CareerPlanStep) TableName() string { return "career_plan_steps" }
