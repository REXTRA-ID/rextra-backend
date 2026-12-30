// Package portfolio_profile shows what the portfolio says about a user: the
// skills in it, and the public page the user can share.
package portfolio_profile

import (
	"context"
	"slices"
	"strings"
	"time"

	"rextra-backend/internal/entity"
	career_plan "rextra-backend/internal/modules/career_plan/service"
	"rextra-backend/internal/modules/cv"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	db  *gorm.DB
	now func() time.Time
}

func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

type (
	SkillActivity struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	// Skill is one skill the portfolio shows. NeededFor lists the target
	// positions of the user's career plans that call for it.
	Skill struct {
		Name       string          `json:"name"`
		Activities []SkillActivity `json:"activities"`
		NeededFor  []string        `json:"needed_for"`
	}
)

func dbError(err error) error {
	if err == nil {
		return nil
	}
	return myerror.DatabaseError(err)
}

// SkillOptions are the skill and tool names Kamus Karier knows.
func (s *Service) SkillOptions(ctx context.Context) ([]string, error) {
	names := []string{}
	err := s.db.WithContext(ctx).Raw(`SELECT name FROM skills UNION SELECT name FROM tools ORDER BY name`).Scan(&names).Error
	return names, dbError(err)
}

// Detect finds the known skills that a text names, as suggestions for tags.
func (s *Service) Detect(ctx context.Context, text string) ([]string, error) {
	names, err := s.SkillOptions(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(names, func(n string) bool { return cv.SkillSentence(text, n) == "" }), nil
}

// Skills lists the skills of the whole portfolio, those the career plans need
// first, then by the number of activities.
func (s *Service) Skills(ctx context.Context, userID uuid.UUID) ([]Skill, error) {
	db := s.db.WithContext(ctx)
	names, err := s.SkillOptions(ctx)
	if err != nil {
		return nil, err
	}
	var activities []entity.PortfolioActivity
	if err := db.Where("user_id = ?", userID).Order("start_date DESC, created_at DESC").Find(&activities).Error; err != nil {
		return nil, dbError(err)
	}
	needed, err := career_plan.NeededSkills(db, userID)
	if err != nil {
		return nil, dbError(err)
	}
	known := map[string]bool{}
	for _, n := range names {
		known[strings.ToLower(n)] = true
	}
	for _, a := range activities {
		for _, tag := range a.Skills {
			if key := strings.ToLower(tag); !known[key] {
				known[key] = true
				names = append(names, tag)
			}
		}
	}
	out := []Skill{}
	for _, name := range names {
		k := Skill{Name: name, NeededFor: needed[strings.ToLower(name)]}
		if k.NeededFor == nil {
			k.NeededFor = []string{}
		}
		for _, a := range activities {
			if _, shown := cv.ActivitySkill(a, name); shown {
				k.Activities = append(k.Activities, SkillActivity{ID: a.ID.String(), Name: a.Name})
			}
		}
		if len(k.Activities) > 0 {
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, func(a, b Skill) int {
		if (len(a.NeededFor) > 0) != (len(b.NeededFor) > 0) {
			if len(a.NeededFor) > 0 {
				return -1
			}
			return 1
		}
		if d := len(b.Activities) - len(a.Activities); d != 0 {
			return d
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}
