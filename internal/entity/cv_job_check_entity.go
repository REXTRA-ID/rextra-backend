package entity

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// CVJobRequirement is one thing a job ad asks for. Quote is the ad's own words.
type CVJobRequirement struct {
	Label    string `json:"label"`
	Quote    string `json:"quote"`
	Kind     string `json:"kind"`     // skill, tool, education, experience, language, other
	Priority string `json:"priority"` // required or preferred
	// Terms are the names a CV may use for a skill or tool.
	Terms []string `json:"terms"`
}

type CVJobPosition struct {
	Title        string             `json:"title"`
	Requirements []CVJobRequirement `json:"requirements"`
}

type CVJobPositions []CVJobPosition

// CVJobCheck is a job ad the user pasted to compare with one CV draft. The
// result is not stored: it is computed from the CV as it is now.
type CVJobCheck struct {
	ID           uuid.UUID      `gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID       uuid.UUID      `gorm:"type:uuid;not null;uniqueIndex:idx_cv_job_user_request"`
	RequestID    string         `gorm:"size:64;not null;uniqueIndex:idx_cv_job_user_request"`
	CVDocumentID uuid.UUID      `gorm:"column:cv_document_id;type:uuid;not null;index"`
	Company      string         `gorm:"size:150;not null;default:''"`
	Language     string         `gorm:"size:2;not null;default:''"`
	AdText       string         `gorm:"type:text;not null"`
	Positions    CVJobPositions `gorm:"type:jsonb;not null"`
	CreatedAt    time.Time

	Document CVDocument `gorm:"foreignKey:CVDocumentID;constraint:OnDelete:CASCADE"`
}

func (CVJobCheck) TableName() string { return "cv_job_checks" }

func (p *CVJobPositions) Scan(value any) error {
	switch v := value.(type) {
	case string:
		return json.Unmarshal([]byte(v), p)
	case []byte:
		return json.Unmarshal(v, p)
	default:
		return errors.New("cv job positions: unsupported type")
	}
}

// Value returns a string: []byte would be sent as bytea under the simple protocol.
func (p CVJobPositions) Value() (driver.Value, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}
