package entity

import (
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

type PersonaType string

const (
	Pathfinder PersonaType = "pathfinder"
	Builder    PersonaType = "builder"
	Achiever   PersonaType = "achiever"
)

type Persona struct {
	ID                        uuid.UUID   `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID                    uuid.UUID   `json:"user_id" gorm:"not null"`
	PersonaType               PersonaType `json:"persona_type" gorm:"default:'pathfinder';not null"`
	// JSON array of up to 3 dream professions typed in the questionnaire.
	CareerAspirations datatypes.JSON `json:"career_aspirations" gorm:"type:jsonb;default:'[]';not null"`
	EducationSaved            bool        `json:"education_saved" gorm:"default:false;not null"`
	CareerRecommendationTired bool        `json:"career_recommendation_tired" gorm:"default:false;not null"`
	CareerDictionaryAccessed  bool        `json:"career_dictionary_accessed" gorm:"default:false;not null"`
	CareerPlanCreated         bool        `json:"career_plan_created" gorm:"default:false;not null"`
	PorfolioRecorded          bool        `json:"portfolio_recorded" gorm:"default:false;not null"`
	ExplorationAIUsed         bool        `json:"exploration_ai_used" gorm:"default:false;not null"`
	CVCreated                 bool        `json:"cv_created" gorm:"default:false;not null"`
	InterviewSimulated        bool        `json:"interview_simulated" gorm:"default:false;not null"`
	LinkedinOptimaze          bool        `json:"linkedin_optimaze" gorm:"default:false;not null"`
	IntershipPlanReported     bool        `json:"intership_plan_reported" gorm:"default:false;not null"`
	// Uji Kecocokan Profesi: a mission in the app's Builder and Achiever
	// lists. It does not count toward the automatic persona upgrade.
	ProfessionFitChecked bool `json:"profession_fit_checked" gorm:"default:false;not null"`
	Timestamp
}

func (p Persona) IsPathfinderComplete() bool {
	return p.EducationSaved &&
		p.CareerRecommendationTired &&
		p.CareerDictionaryAccessed &&
		p.CareerPlanCreated
}

// IsBuilderComplete: the portfolio mission is done, which the service only
// allows once the user has at least 5 Portofolio activities. The AI
// recommendation and CV missions do not block the step to Achiever.
func (p Persona) IsBuilderComplete() bool {
	return p.PorfolioRecorded
}

// AttemptAutoUpgrade moves up as far as the finished missions allow, so a
// Pathfinder who already has the portfolio done does not stop at Builder.
func (p *Persona) AttemptAutoUpgrade() {
	if p.PersonaType == Pathfinder && p.IsPathfinderComplete() {
		p.PersonaType = Builder
	}
	if p.PersonaType == Builder && p.IsBuilderComplete() {
		p.PersonaType = Achiever
	}
}

func (p *Persona) TableName() string {
	return "personas"
}
