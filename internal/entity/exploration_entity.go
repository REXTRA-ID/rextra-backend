package entity

import (
	"time"

	"github.com/google/uuid"
)

// ExplorationActivity is an activity a user plans or follows (Eksplorasi,
// Pantau Kegiatan): a course, a competition, an internship, ...
type ExplorationActivity struct {
	ID                  uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID              uuid.UUID  `json:"user_id" gorm:"type:uuid;index;uniqueIndex:idx_exploration_user_catalog;not null"`
	Name                string     `json:"name" gorm:"not null"`
	Type                string     `json:"type" gorm:"not null"`
	Organizer           string     `json:"organizer" gorm:"not null;default:''"`
	HasSelection        bool       `json:"has_selection" gorm:"not null;default:false"`
	Status              string     `json:"status" gorm:"not null"`
	StartDate           *time.Time `json:"start_date" gorm:"type:date"`
	EndDate             *time.Time `json:"end_date" gorm:"type:date"`
	Link                string     `json:"link" gorm:"not null;default:''"`
	Notes               string     `json:"notes" gorm:"type:text;not null;default:''"`
	PortfolioActivityID *uuid.UUID `json:"portfolio_activity_id" gorm:"type:uuid;index"`
	// CatalogItemID links an activity started from Jelajah Kegiatan; a user
	// tracks a catalog item at most once.
	CatalogItemID     *uuid.UUID              `json:"catalog_item_id" gorm:"type:uuid;uniqueIndex:idx_exploration_user_catalog"`
	CatalogItem       *ExplorationCatalogItem `json:"-" gorm:"foreignKey:CatalogItemID;constraint:OnDelete:SET NULL"`
	PortfolioActivity *PortfolioActivity      `json:"-" gorm:"foreignKey:PortfolioActivityID;constraint:OnDelete:SET NULL"`
	Stages            []ExplorationStage      `json:"stages,omitempty" gorm:"foreignKey:ActivityID;constraint:OnDelete:CASCADE"`
	CreatedAt         time.Time               `json:"created_at"`
	UpdatedAt         time.Time               `json:"updated_at"`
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

// ExplorationCatalogItem is one activity in Jelajah Kegiatan, the catalog
// managed by admins. Labels follow the RFS Eksplorasi table; which ones apply
// depends on the type, so each is optional.
type ExplorationCatalogItem struct {
	ID                   uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	Title                string     `json:"title" gorm:"not null"`
	Type                 string     `json:"type" gorm:"not null;index"`
	Organizer            string     `json:"organizer" gorm:"not null;default:''"`
	Description          string     `json:"description" gorm:"type:text;not null;default:''"`
	Link                 string     `json:"link" gorm:"not null;default:''"`
	Mode                 *string    `json:"mode" gorm:"size:20"`
	WorkScheme           *string    `json:"work_scheme" gorm:"size:20"`
	City                 string     `json:"city" gorm:"not null;default:''"`
	Province             string     `json:"province" gorm:"not null;default:''"`
	Compensation         *string    `json:"compensation" gorm:"size:20"`
	Cost                 *string    `json:"cost" gorm:"size:20"`
	Duration             *string    `json:"duration" gorm:"size:20"`
	RegistrationDeadline *time.Time `json:"registration_deadline" gorm:"type:date;index"`
	StartDate            *time.Time `json:"start_date" gorm:"type:date"`
	EndDate              *time.Time `json:"end_date" gorm:"type:date"`
	IsPublished          bool       `json:"is_published" gorm:"not null;default:false;index"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

func (ExplorationCatalogItem) TableName() string { return "exploration_catalog_items" }
