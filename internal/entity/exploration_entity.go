package entity

import (
	"time"

	"github.com/google/uuid"
)

// ExplorationActivity is an activity a user plans or follows (Eksplorasi,
// Pantau Kegiatan): a course, a competition, an internship, ...
type ExplorationActivity struct {
	ID                  uuid.UUID          `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID              uuid.UUID          `json:"user_id" gorm:"type:uuid;index;not null"`
	Name                string             `json:"name" gorm:"not null"`
	Type                string             `json:"type" gorm:"not null"`
	Organizer           string             `json:"organizer" gorm:"not null;default:''"`
	HasSelection        bool               `json:"has_selection" gorm:"not null;default:false"`
	Status              string             `json:"status" gorm:"not null"`
	StartDate           *time.Time         `json:"start_date" gorm:"type:date"`
	EndDate             *time.Time         `json:"end_date" gorm:"type:date"`
	Link                string             `json:"link" gorm:"not null;default:''"`
	Notes               string             `json:"notes" gorm:"type:text;not null;default:''"`
	PortfolioActivityID *uuid.UUID         `json:"portfolio_activity_id" gorm:"type:uuid;index"`
	PortfolioActivity   *PortfolioActivity `json:"-" gorm:"foreignKey:PortfolioActivityID;constraint:OnDelete:SET NULL"`
	Stages              []ExplorationStage `json:"stages,omitempty" gorm:"foreignKey:ActivityID;constraint:OnDelete:CASCADE"`
	CreatedAt           time.Time          `json:"created_at"`
	UpdatedAt           time.Time          `json:"updated_at"`
}

func (ExplorationActivity) TableName() string { return "exploration_activities" }

// ExplorationStage is one step of a selection: registration, test, interview, ...
type ExplorationStage struct {
	ID         uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	ActivityID uuid.UUID  `json:"activity_id" gorm:"type:uuid;index;not null"`
	Position   int        `json:"position" gorm:"not null"`
	Name       string     `json:"name" gorm:"not null"`
	Date       *time.Time `json:"date" gorm:"type:date"`
	Status     string     `json:"status" gorm:"not null"`
}

func (ExplorationStage) TableName() string { return "exploration_stages" }
