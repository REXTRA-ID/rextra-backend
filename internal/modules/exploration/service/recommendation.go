package service

import (
	"context"
	"slices"
	"strings"

	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	career_plan "rextra-backend/internal/modules/career_plan/service"
	"rextra-backend/internal/modules/cv"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
)

const maxRecommendations = 20

type missingSkill struct {
	name     string
	required bool
}

type targetPosition struct {
	name   string
	labels []string
}

// Recommendations ranks the open catalog items by what they name: skills the
// target positions need and the portfolio does not show yet, and the target
// positions themselves. A title weighs more than a description, a required
// skill more than a suggested one. No AI and no tokens.
func (s *explorationService) Recommendations(ctx context.Context, userID string) (dto_response.ExplorationRecommendations, error) {
	out := dto_response.ExplorationRecommendations{Positions: []string{}, UnknownPositions: []string{},
		MissingSkills: []string{}, Items: []dto_response.ExplorationRecommendation{}}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return out, myerror.InvalidRequest(err)
	}
	db := s.db.WithContext(ctx)
	targets, hasPlan, err := career_plan.Gaps(db, uid)
	if err != nil {
		return out, myerror.DatabaseError(err)
	}
	out.HasPlan = hasPlan

	var missing []missingSkill
	var positions []targetPosition
	at := map[string]int{}
	for _, t := range targets {
		out.Positions = append(out.Positions, t.Position)
		p := targetPosition{name: t.Position, labels: []string{t.Position}}
		if t.Profession == "" {
			out.UnknownPositions = append(out.UnknownPositions, t.Position)
		} else {
			labels, err := cv.ProfessionLabels(db, t.Profession)
			if err != nil {
				return out, myerror.DatabaseError(err)
			}
			p.labels = append(p.labels, labels...)
		}
		positions = append(positions, p)
		for _, k := range t.Skills {
			if k.Status == career_plan.SkillShown {
				continue
			}
			key, required := strings.ToLower(k.Name), k.Priority == "wajib"
			if i, seen := at[key]; seen {
				missing[i].required = missing[i].required || required
				continue
			}
			at[key] = len(missing)
			missing = append(missing, missingSkill{k.Name, required})
		}
	}
	slices.SortStableFunc(missing, func(a, b missingSkill) int { return weight(b, 1) - weight(a, 1) })
	for _, k := range missing {
		out.MissingSkills = append(out.MissingSkills, k.name)
	}
	if len(positions) == 0 {
		return out, nil
	}

	var rows []entity.ExplorationCatalogItem
	if err := db.Where("is_published").
		Where("registration_deadline IS NULL OR registration_deadline >= ?", s.today().Format(dateLayout)).
		Where("NOT EXISTS (SELECT 1 FROM exploration_activities a WHERE a.catalog_item_id = exploration_catalog_items.id AND a.user_id = ?)", uid).
		Order("registration_deadline ASC NULLS LAST").Order("created_at DESC").Order("id").Find(&rows).Error; err != nil {
		return out, myerror.DatabaseError(err)
	}
	type scored struct {
		dto_response.ExplorationRecommendation
		score int
	}
	var found []scored
	for _, r := range rows {
		it := scored{ExplorationRecommendation: dto_response.ExplorationRecommendation{Skills: []string{}, Positions: []string{}}}
		for _, k := range missing {
			switch {
			case cv.SkillSentence(r.Title, k.name) != "":
				it.score += weight(k, 2)
			case cv.SkillSentence(r.Description, k.name) != "":
				it.score += weight(k, 1)
			default:
				continue
			}
			it.Skills = append(it.Skills, k.name)
		}
		for _, p := range positions {
			switch {
			case cv.Names(r.Title, p.labels):
				it.score += 3
			case cv.Names(r.Description, p.labels):
				it.score++
			default:
				continue
			}
			it.Positions = append(it.Positions, p.name)
		}
		if it.score > 0 {
			it.ExplorationCatalogItem = s.catalogResponse(r, "")
			found = append(found, it)
		}
	}
	// Rows are already in deadline order, which breaks ties.
	slices.SortStableFunc(found, func(a, b scored) int { return b.score - a.score })
	for _, f := range found[:min(len(found), maxRecommendations)] {
		out.Items = append(out.Items, f.ExplorationRecommendation)
	}
	return out, nil
}

func weight(k missingSkill, place int) int {
	if k.required {
		return 2 * place
	}
	return place
}
