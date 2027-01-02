package entity

import (
	"time"

	"github.com/google/uuid"
)

type Role string

const (
	RoleAdmin  Role = "ADMIN"
	RoleExpert Role = "EXPERT"
	RoleUser   Role = "USER"
	RoleClub   Role = "CLUB"
)

// What the user is studying as. Empty on accounts that were never asked.
const (
	StudyStatusStudent    = "siswa"
	StudyStatusUniversity = "mahasiswa"

	SchoolTypeSMA = "sma"
	SchoolTypeSMK = "smk"
)

type User struct {
	ID              uuid.UUID `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	ProfileImageUrl string    `json:"profile_image_url"`
	Fullname        string    `json:"fullname" gorm:"not null"`
	Email           string    `json:"email" gorm:"uniqueIndex;not null"`
	Password        string    `json:"password" gorm:"not null"`
	IsVerified      bool      `json:"is_verified" gorm:"default:false;not null"`
	PhoneNumber     string    `json:"phone_number" gorm:"not null"`
	Role            Role      `json:"role" gorm:"default:USER;not null"`
	Institution     string    `json:"institution" gorm:"default:'';not null"`
	Semester        *int      `json:"semester"`
	StudyStatus     string    `json:"study_status" gorm:"size:20;default:'';not null"`
	SchoolType      string    `json:"school_type" gorm:"size:10;default:'';not null"`
	Grade           *int      `json:"grade"`
	Major           string    `json:"major" gorm:"size:100;default:'';not null"`
	// BirthDate is set once by the user; nil until then. See user_age.go.
	BirthDate *time.Time `json:"-" gorm:"type:date"`
	// AIConsentAt is when the user agreed to the use of AI; nil when never
	// asked or withdrawn.
	AIConsentAt *time.Time `json:"-"`

	Membership *Memberships `json:"membership,omitempty" gorm:"foreignKey:UserID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
}

// StudyComplete says whether the study data the app asks for is all there.
func (u *User) StudyComplete() bool {
	if u.Institution == "" {
		return false
	}
	switch u.StudyStatus {
	case StudyStatusUniversity:
		return u.Semester != nil
	case StudyStatusStudent:
		return u.SchoolType != "" && u.Grade != nil && u.Major != ""
	}
	return false
}

func (u *User) TableName() string {
	return "users"
}
