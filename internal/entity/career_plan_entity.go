package entity

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

// CareerPlan is one Rencana Karier: a target profession and the context the
// student filled in. A user may keep several plans, one per profession.
type CareerPlan struct {
	ID              uuid.UUID      `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID          uuid.UUID      `json:"user_id" gorm:"type:uuid;index;not null"`
	Name            string         `json:"name" gorm:"not null"`
	StudyProgram    string         `json:"study_program" gorm:"not null"`
	Level           string         `json:"level" gorm:"not null"`
	GraduationYear  int            `json:"graduation_year" gorm:"not null"`
	GoalTerm        string         `json:"goal_term" gorm:"not null"`
	CareerFields    datatypes.JSON `json:"career_fields" gorm:"type:jsonb;default:'[]';not null"`
	TargetPositions datatypes.JSON `json:"target_positions" gorm:"type:jsonb;default:'[]';not null"`
	Skills          datatypes.JSON `json:"skills" gorm:"type:jsonb;default:'[]';not null"`
	Industries      datatypes.JSON `json:"industries" gorm:"type:jsonb;default:'[]';not null"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}

func (CareerPlan) TableName() string { return "career_plans" }
