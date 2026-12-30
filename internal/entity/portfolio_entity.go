package entity

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PortfolioSemester groups a student's activities for one semester.
type PortfolioSemester struct {
	ID         uuid.UUID           `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID     uuid.UUID           `json:"user_id" gorm:"type:uuid;not null;uniqueIndex:idx_portfolio_user_semester"`
	Semester   int                 `json:"semester" gorm:"not null;uniqueIndex:idx_portfolio_user_semester"`
	Status     string              `json:"status" gorm:"not null"`
	Activities []PortfolioActivity `json:"activities,omitempty" gorm:"foreignKey:SemesterID;constraint:OnDelete:CASCADE"`
	CreatedAt  time.Time           `json:"created_at"`
	UpdatedAt  time.Time           `json:"updated_at"`
}

func (PortfolioSemester) TableName() string { return "portfolio_semesters" }

// PortfolioActivity is one entry (course, project, organisation, ...).
type PortfolioActivity struct {
	ID         uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	SemesterID uuid.UUID  `json:"semester_id" gorm:"type:uuid;index;not null"`
	UserID     uuid.UUID  `json:"user_id" gorm:"type:uuid;index;not null"`
	Name       string     `json:"name" gorm:"not null"`
	Category   string     `json:"category" gorm:"not null"`
	IsFinished bool       `json:"is_finished" gorm:"not null;default:false"`
	StartDate  time.Time  `json:"start_date" gorm:"type:date;not null"`
	EndDate    *time.Time `json:"end_date" gorm:"type:date"`
	Role       string     `json:"role" gorm:"not null"`
	Activities string     `json:"activities" gorm:"type:text;not null;default:''"`
	Outcomes   string     `json:"outcomes" gorm:"type:text;not null;default:''"`
	// Optional details a CV needs: where it happened and a proof link.
	Organization string `json:"organization" gorm:"size:150;not null;default:''"`
	Location     string `json:"location" gorm:"size:100;not null;default:''"`
	ProofLink    string `json:"proof_link" gorm:"size:500;not null;default:''"`
	// Skills are the tags the user confirmed for this activity.
	Skills []string `json:"skills" gorm:"serializer:json;type:jsonb;not null;default:'[]'"`
	// Review is the last AI review; ReviewsUsed counts them against the limit.
	Review      *CVReview `json:"-" gorm:"type:jsonb"`
	ReviewsUsed int       `json:"-" gorm:"not null;default:0"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (PortfolioActivity) TableName() string { return "portfolio_activities" }

// BeforeSave keeps the column a JSON list for callers that set no skills.
func (a *PortfolioActivity) BeforeSave(*gorm.DB) error {
	if a.Skills == nil {
		a.Skills = []string{}
	}
	return nil
}
