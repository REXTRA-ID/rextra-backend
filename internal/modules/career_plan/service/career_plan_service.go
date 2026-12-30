package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

const (
	maxPlansPerUser = 10
	maxListItems    = 10
	maxSkills       = 30 // one profession alone lists up to 12
	maxItemRunes    = 60
	maxTextRunes    = 100
)

var (
	validLevels    = map[string]bool{"SMA": true, "SMK": true, "D3": true, "D4": true, "S1": true, "S2": true, "S3": true}
	validGoalTerms = map[string]bool{"short": true, "medium": true, "long": true}
)

type (
	CareerPlanService interface {
		List(ctx context.Context, userID string) ([]dto_response.CareerPlan, error)
		Create(ctx context.Context, userID string, req dto_request.CareerPlanRequest) (dto_response.CareerPlan, error)
		Get(ctx context.Context, userID, id string) (dto_response.CareerPlan, error)
		Update(ctx context.Context, userID, id string, req dto_request.CareerPlanRequest) (dto_response.CareerPlan, error)
		Delete(ctx context.Context, userID, id string) error

		Options(ctx context.Context) ([]ProfessionOption, error)
		Roadmap(ctx context.Context, userID, id string) (Roadmap, error)
		SuggestSteps(ctx context.Context, userID, id string) (int, error)
		AddStep(ctx context.Context, userID, id string, req StepRequest) (Step, error)
		UpdateStep(ctx context.Context, userID, id, stepID string, req StepRequest) (Step, error)
		DeleteStep(ctx context.Context, userID, id, stepID string) error
	}

	careerPlanService struct {
		db  *gorm.DB
		now func() time.Time
	}
)

func NewCareerPlan(db *gorm.DB) CareerPlanService {
	return &careerPlanService{db: db, now: func() time.Time { return time.Now().In(jakarta) }}
}

func invalid(format string, a ...any) error {
	return myerror.InvalidRequest(fmt.Errorf(format, a...))
}

// cleanList trims entries, drops blanks and duplicates, and enforces limits.
func cleanList(field string, in []string, limit int) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" || seen[strings.ToLower(v)] {
			continue
		}
		if utf8.RuneCountInString(v) > maxItemRunes {
			return nil, invalid("%s: each entry at most %d characters", field, maxItemRunes)
		}
		seen[strings.ToLower(v)] = true
		out = append(out, v)
	}
	if len(out) > limit {
		return nil, invalid("%s: at most %d entries", field, limit)
	}
	return out, nil
}

func cleanText(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid("%s: required", field)
	}
	if utf8.RuneCountInString(v) > maxTextRunes {
		return "", invalid("%s: at most %d characters", field, maxTextRunes)
	}
	return v, nil
}

func toJSON(v []string) datatypes.JSON {
	b, _ := json.Marshal(v)
	return datatypes.JSON(b)
}

func fromJSON(b datatypes.JSON) []string {
	out := []string{}
	_ = json.Unmarshal(b, &out)
	return out
}

// applyRequest validates req and writes it onto plan.
func applyRequest(plan *entity.CareerPlan, req dto_request.CareerPlanRequest) error {
	var err error
	if plan.Name, err = cleanText("name", req.Name); err != nil {
		return err
	}
	if plan.StudyProgram, err = cleanText("study_program", req.StudyProgram); err != nil {
		return err
	}
	level := strings.ToUpper(strings.TrimSpace(req.Level))
	if !validLevels[level] {
		return invalid("level: must be one of SMA, SMK, D3, D4, S1, S2, S3")
	}
	plan.Level = level
	if req.GraduationYear < 1990 || req.GraduationYear > 2100 {
		return invalid("graduation_year: must be between 1990 and 2100")
	}
	plan.GraduationYear = req.GraduationYear
	if !validGoalTerms[req.GoalTerm] {
		return invalid("goal_term: must be short, medium or long")
	}
	plan.GoalTerm = req.GoalTerm

	lists := []struct {
		name string
		in   []string
		dst  *datatypes.JSON
	}{
		{"career_fields", req.CareerFields, &plan.CareerFields},
		{"target_positions", req.TargetPositions, &plan.TargetPositions},
		{"skills", req.Skills, &plan.Skills},
		{"industries", req.Industries, &plan.Industries},
	}
	for _, l := range lists {
		limit := maxListItems
		if l.name == "skills" {
			limit = maxSkills
		}
		cleaned, err := cleanList(l.name, l.in, limit)
		if err != nil {
			return err
		}
		if l.name == "target_positions" && len(cleaned) == 0 {
			return invalid("target_positions: at least one entry")
		}
		*l.dst = toJSON(cleaned)
	}
	return nil
}

func toResponse(p entity.CareerPlan) dto_response.CareerPlan {
	return dto_response.CareerPlan{
		ID: p.ID.String(), Name: p.Name, StudyProgram: p.StudyProgram,
		Level: p.Level, GraduationYear: p.GraduationYear, GoalTerm: p.GoalTerm,
		CareerFields: fromJSON(p.CareerFields), TargetPositions: fromJSON(p.TargetPositions),
		Skills: fromJSON(p.Skills), Industries: fromJSON(p.Industries),
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func parseUser(userID string) (uuid.UUID, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return uuid.Nil, myerror.InvalidRequest(err)
	}
	return id, nil
}

func (s *careerPlanService) find(ctx context.Context, userID, id string) (entity.CareerPlan, error) {
	var plan entity.CareerPlan
	planID, err := uuid.Parse(id)
	if err != nil {
		return plan, myerror.RecordNotFound("career plan")
	}
	err = s.db.WithContext(ctx).Where("id = ? AND user_id = ?", planID, userID).First(&plan).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return plan, myerror.RecordNotFound("career plan")
	}
	if err != nil {
		return plan, myerror.DatabaseError(err)
	}
	return plan, nil
}

func (s *careerPlanService) List(ctx context.Context, userID string) ([]dto_response.CareerPlan, error) {
	var plans []entity.CareerPlan
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("updated_at DESC").Find(&plans).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	out := make([]dto_response.CareerPlan, 0, len(plans))
	for _, p := range plans {
		out = append(out, toResponse(p))
	}
	return out, nil
}

func (s *careerPlanService) Create(ctx context.Context, userID string, req dto_request.CareerPlanRequest) (dto_response.CareerPlan, error) {
	uid, err := parseUser(userID)
	if err != nil {
		return dto_response.CareerPlan{}, err
	}
	plan := entity.CareerPlan{UserID: uid}
	if err := applyRequest(&plan, req); err != nil {
		return dto_response.CareerPlan{}, err
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&entity.CareerPlan{}).Where("user_id = ?", uid).Count(&count).Error; err != nil {
		return dto_response.CareerPlan{}, myerror.DatabaseError(err)
	}
	if count >= maxPlansPerUser {
		return dto_response.CareerPlan{}, invalid("at most %d career plans per user", maxPlansPerUser)
	}
	if err := s.db.WithContext(ctx).Create(&plan).Error; err != nil {
		return dto_response.CareerPlan{}, myerror.DatabaseError(err)
	}
	return toResponse(plan), nil
}

func (s *careerPlanService) Get(ctx context.Context, userID, id string) (dto_response.CareerPlan, error) {
	plan, err := s.find(ctx, userID, id)
	if err != nil {
		return dto_response.CareerPlan{}, err
	}
	return toResponse(plan), nil
}

func (s *careerPlanService) Update(ctx context.Context, userID, id string, req dto_request.CareerPlanRequest) (dto_response.CareerPlan, error) {
	plan, err := s.find(ctx, userID, id)
	if err != nil {
		return dto_response.CareerPlan{}, err
	}
	if err := applyRequest(&plan, req); err != nil {
		return dto_response.CareerPlan{}, err
	}
	if err := s.db.WithContext(ctx).Save(&plan).Error; err != nil {
		return dto_response.CareerPlan{}, myerror.DatabaseError(err)
	}
	return toResponse(plan), nil
}

func (s *careerPlanService) Delete(ctx context.Context, userID, id string) error {
	plan, err := s.find(ctx, userID, id)
	if err != nil {
		return err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("plan_id = ?", plan.ID).Delete(&entity.CareerPlanStep{}).Error; err != nil {
			return err
		}
		return tx.Delete(&plan).Error
	})
	if err != nil {
		return myerror.DatabaseError(err)
	}
	return nil
}
