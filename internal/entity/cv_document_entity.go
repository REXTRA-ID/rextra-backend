package entity

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// CVDocument is one CV draft. A new AI draft is always a new row, so a paid
// regeneration never overwrites the user's edits.
type CVDocument struct {
	ID     uuid.UUID `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID uuid.UUID `json:"user_id" gorm:"type:uuid;not null;uniqueIndex:idx_cv_user_request;index"`
	// RequestID is chosen by the app per "Buat draf" tap: a retry with the
	// same id returns the same draft and is charged once.
	RequestID      string    `json:"-" gorm:"size:64;not null;uniqueIndex:idx_cv_user_request"`
	Title          string    `json:"title" gorm:"size:150;not null"`
	Language       string    `json:"language" gorm:"size:2;not null"`
	TargetPosition string    `json:"target_position" gorm:"size:150;not null"`
	Content        CVContent `json:"content" gorm:"type:jsonb;not null"`
	// Review is the last AI review; ReviewsUsed counts them against the limit.
	Review      *CVReview `json:"-" gorm:"type:jsonb"`
	ReviewsUsed int       `json:"-" gorm:"not null;default:0"`
	// JobChecksUsed counts job ads compared with this draft; JobReads also
	// counts pasted texts that were no job ad.
	JobChecksUsed int `json:"-" gorm:"not null;default:0"`
	JobReads      int `json:"-" gorm:"not null;default:0"`
	// Job is set on a version made for one job ad.
	Job       *CVJob    `json:"job" gorm:"type:jsonb"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	User User `json:"-" gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE"`
}

func (CVDocument) TableName() string { return "cv_documents" }

type CVContact struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
	City  string `json:"city"`
}

type CVLink struct {
	Platform string `json:"platform"`
	Label    string `json:"label"`
	URL      string `json:"url"`
}

type CVSummary struct {
	Suggestion string `json:"suggestion"`
	Text       string `json:"text"`
}

type CVEducation struct {
	Level       string `json:"level"`
	Institution string `json:"institution"`
	Program     string `json:"program"`
	Start       string `json:"start"`
	End         string `json:"end"`
	Ongoing     bool   `json:"ongoing"`
	GPA         string `json:"gpa"`
}

// CVItem is one Portofolio activity as it appears in the CV.
type CVItem struct {
	ActivityID   string   `json:"activity_id"`
	Category     string   `json:"category"`
	Section      string   `json:"section"`
	Title        string   `json:"title"`
	Name         string   `json:"name"`
	Organization string   `json:"organization"`
	Location     string   `json:"location"`
	Start        string   `json:"start"`
	End          string   `json:"end"`
	ProofLink    string   `json:"proof_link"`
	Original     string   `json:"original"`
	Suggestion   []string `json:"suggestion"`
	Bullets      []string `json:"bullets"`
	Relevant     bool     `json:"relevant"`
	Included     bool     `json:"included"`
}

type CVSkills struct {
	Hard  []string `json:"hard"`
	Tools []string `json:"tools"`
	Soft  []string `json:"soft"`
}

type CVSpokenLanguage struct {
	Name  string `json:"name"`
	Level string `json:"level"`
}

type CVQuestion struct {
	ActivityID string `json:"activity_id"`
	Question   string `json:"question"`
}

type CVContent struct {
	Contact   CVContact          `json:"contact"`
	Links     []CVLink           `json:"links"`
	Summary   CVSummary          `json:"summary"`
	Education []CVEducation      `json:"education"`
	Items     []CVItem           `json:"items"`
	Skills    CVSkills           `json:"skills"`
	Languages []CVSpokenLanguage `json:"languages"`
	Questions []CVQuestion       `json:"questions"`
}

// CVFinding is what the AI said about one text. It no longer applies once
// that text (Before) is changed.
type CVFinding struct {
	ActivityID string `json:"activity_id"` // or "summary"
	Before     string `json:"before"`
	Issue      string `json:"issue"`
	Suggestion string `json:"suggestion"`
}

type CVReview struct {
	At       time.Time   `json:"at"`
	Findings []CVFinding `json:"findings"`
	// Known holds hashes of the reviewed texts and of the AI's suggestions.
	Known []string `json:"known"`
	// InternalScore is 0..100, kept for calibration and never shown.
	InternalScore int `json:"internal_score"`
}

func (r *CVReview) Scan(value any) error {
	switch v := value.(type) {
	case string:
		return json.Unmarshal([]byte(v), r)
	case []byte:
		return json.Unmarshal(v, r)
	default:
		return errors.New("cv review: unsupported type")
	}
}

func (r CVReview) Value() (driver.Value, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// Scan reads jsonb, which arrives as text under the simple protocol.
func (c *CVContent) Scan(value any) error {
	switch v := value.(type) {
	case string:
		return json.Unmarshal([]byte(v), c)
	case []byte:
		return json.Unmarshal(v, c)
	default:
		return errors.New("cv content: unsupported type")
	}
}

// Value returns a string: []byte would be sent as bytea under the simple protocol.
func (c CVContent) Value() (driver.Value, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}
