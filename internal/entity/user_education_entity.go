package entity

import (
	"time"

	"github.com/google/uuid"
)

const (
	EducationOngoing   = "ongoing"
	EducationCompleted = "completed"
	EducationPlanned   = "planned"
)

// UserEducation is one record of Jejak Studi. Months are stored as day 1.
// EndMonth and GPA are estimates while the record is ongoing or planned and
// final once it is completed.
type UserEducation struct {
	ID     uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID uuid.UUID `gorm:"type:uuid;not null;index;uniqueIndex:idx_user_educations_client,priority:1,where:client_id <> '';uniqueIndex:idx_user_educations_ongoing,where:status = 'ongoing'"`
	// ClientID is the id the phone gave the record, so a retried save or
	// import finds the same row. Empty when none was sent.
	ClientID string `gorm:"size:64;not null;default:'';uniqueIndex:idx_user_educations_client,priority:2"`
	Status   string `gorm:"size:12;not null"`
	Type     string `gorm:"size:20;not null;default:'reguler'"`
	Level    string `gorm:"size:12;not null"`

	Institution string    `gorm:"not null;default:''"`
	Faculty     string    `gorm:"not null;default:''"`
	Program     string    `gorm:"not null;default:''"`
	StartMonth  time.Time `gorm:"type:date;not null"`
	EndMonth    time.Time `gorm:"type:date;not null"`

	// College, ongoing.
	CurrentSemester      *int
	CurrentSemesterStart *time.Time `gorm:"type:date"`
	NextSemester         *int
	NextSemesterStart    *time.Time `gorm:"type:date"`
	IsFinalSemester      bool       `gorm:"not null;default:false"`
	// School, ongoing: 10..12, SMK up to 13.
	Grade *int

	GPA            *float64 `gorm:"type:numeric(3,2)"`
	TotalSemesters *int
	FinalScore     string `gorm:"not null;default:''"`

	ExchangeProgram string `gorm:"not null;default:''"`
	HostInstitution string `gorm:"not null;default:''"`
	HostCountry     string `gorm:"not null;default:''"`

	// LastTransitionAt is when the status, semester or grade last moved on.
	LastTransitionAt *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (UserEducation) TableName() string { return "user_educations" }

const (
	EducationEventCreated = "created"
	EducationEventImport  = "imported"
	EducationEventStatus  = "status_changed"
	EducationEventPeriod  = "period_changed"
	EducationEventDeleted = "deleted"
)

// EducationLog is the audit trail of Jejak Studi. It outlives a deleted
// record, so it holds no institution, program or grade point.
type EducationLog struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID      uuid.UUID `gorm:"type:uuid;not null;index"`
	EducationID uuid.UUID `gorm:"type:uuid;not null;index"`
	ClientID    string    `gorm:"size:64;not null;default:''"`
	Event       string    `gorm:"size:20;not null"`
	FromStatus  string    `gorm:"size:12;not null;default:''"`
	ToStatus    string    `gorm:"size:12;not null;default:''"`
	FromPeriod  *int      // semester or grade
	ToPeriod    *int
	CreatedAt   time.Time
}

func (EducationLog) TableName() string { return "education_logs" }
