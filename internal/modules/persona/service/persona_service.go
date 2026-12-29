package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/persona/repository"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// minPortfolioActivities is how many Portofolio activities a user needs
// before the portfolio mission counts as done (Builder -> Achiever).
const minPortfolioActivities = 5

const (
	missionLimitPathfinder = 4
	missionLimitBuilder    = 7
	missionLimitAchiever   = 9
)

var staticMissions = []dto_response.PersonaMission{
	{Key: "education_saved", Name: "Simpan Data Pendidikan", Description: "Lengkapi informasi pendidikan terkini dan terdahulu", Order: 1},
	{Key: "career_recommendation_tried", Name: "Coba Kenali Diri", Description: "Gunakan fitur Kenali Diri untuk rekomendasi karier", Order: 2},
	{Key: "career_dictionary_accessed", Name: "Buka Kamus Karier", Description: "Jelajahi dunia kerja digital melalui Kamus Karier", Order: 3},
	{Key: "career_plan_created", Name: "Buat Rencana Karier", Description: "Mulai membuat rencana karier yang jelas dan spesifik", Order: 4},
	{Key: "portfolio_recorded", Name: "Selesaikan Portofolio", Description: "Catat minimal 5 kegiatan di Portofolio", Order: 5},
	{Key: "exploration_ai_used", Name: "Rekomendasi portofolio", Description: "Gunakan rekomendasi pengisian portofolio karier", Order: 6},
	{Key: "cv_created", Name: "Buat CV", Description: "Buat CV profesional dan relevan dengan mudahnya", Order: 7},
	{Key: "interview_simulated", Name: "Simulasi interview", Description: "Penuhi kebutuhan seleksi kerja dengan mentoring", Order: 8},
	{Key: "linkedin_optimize", Name: "Optimasi LinkedIn", Description: "Optimasi branding dengan LinkedIn Analyzer", Order: 9},
}

type (
	PersonaService interface {
		Create(ctx context.Context, req dto_request.CreatePersonaRequest) (dto_response.CreatePersonaResponse, error)
		Get(ctx context.Context, userID string) (*dto_response.GetPersonaResponse, error)
		UpdateMission(ctx context.Context, req dto_request.MissionPersonaCompleteRequest) (dto_response.MissionPersonaCompleteResponse, error)
	}

	personaService struct {
		personaRepository repository.PersonaRepository
		db                *gorm.DB
	}
)

func NewPersona(personaRepository repository.PersonaRepository, db *gorm.DB) PersonaService {
	return &personaService{
		personaRepository: personaRepository,
		db:                db,
	}
}

func (s *personaService) Create(ctx context.Context, req dto_request.CreatePersonaRequest) (dto_response.CreatePersonaResponse, error) {
	if _, exists, _ := s.personaRepository.GetByUserID(ctx, nil, req.UserID); exists {
		return dto_response.CreatePersonaResponse{}, myerror.RecordAlreadyExist("persona")
	}

	aspirations, err := cleanAspirations(req.CareerAspirations)
	if err != nil {
		return dto_response.CreatePersonaResponse{}, myerror.InvalidRequest(err)
	}
	aspirationsJSON, _ := json.Marshal(aspirations)

	userPersonaType := determinePersonaType(req)

	newPersona := entity.Persona{
		UserID:            uuid.MustParse(req.UserID),
		PersonaType:       userPersonaType,
		CareerAspirations: datatypes.JSON(aspirationsJSON),
	}

	createdResult, err := s.personaRepository.Create(ctx, nil, newPersona)
	if err != nil {
		return dto_response.CreatePersonaResponse{}, err
	}

	userMissions := getMissionsWithStatus(createdResult)
	progress := calculateProgress(createdResult, len(userMissions))

	return dto_response.CreatePersonaResponse{
		ID:                 createdResult.ID.String(),
		UserID:             createdResult.UserID.String(),
		PersonaType:        string(createdResult.PersonaType),
		PersonaDescription: personaTypeDescription(createdResult.PersonaType),
		PersonaStartedAt:   createdResult.CreatedAt.String(),
		Progress:           progress,
		Missions:           userMissions,
		CareerAspirations:  aspirationsOf(createdResult),
	}, nil
}

func (s *personaService) Get(ctx context.Context, userID string) (*dto_response.GetPersonaResponse, error) {
	persona, found, err := s.personaRepository.GetByUserID(ctx, nil, userID)
	if err != nil {
		return &dto_response.GetPersonaResponse{}, err
	}
	if !found {
		return nil, nil
	}

	userMissions := getMissionsWithStatus(persona)
	progress := calculateProgress(persona, len(userMissions))

	return &dto_response.GetPersonaResponse{
		ID:                 persona.ID.String(),
		UserID:             persona.UserID.String(),
		PersonaType:        string(persona.PersonaType),
		PersonaDescription: personaTypeDescription(persona.PersonaType),
		PersonaStartedAt:   persona.CreatedAt.String(),
		Progress:           progress,
		Missions:           userMissions,
		MissionStatus:      missionStatus(persona),
		CareerAspirations:  aspirationsOf(persona),
	}, nil
}

func (s *personaService) UpdateMission(ctx context.Context, req dto_request.MissionPersonaCompleteRequest) (dto_response.MissionPersonaCompleteResponse, error) {
	// The app records missions without waiting for each other: lock the row
	// so overlapping requests neither lose a flag nor undo an upgrade.
	var res dto_response.MissionPersonaCompleteResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		res, err = s.updateMission(ctx, tx, req)
		return err
	})
	return res, err
}

func (s *personaService) updateMission(ctx context.Context, tx *gorm.DB, req dto_request.MissionPersonaCompleteRequest) (dto_response.MissionPersonaCompleteResponse, error) {
	existingPersona, found, err := s.personaRepository.GetByUserID(ctx, tx.Clauses(clause.Locking{Strength: "UPDATE"}), req.UserID)
	if err != nil {
		return dto_response.MissionPersonaCompleteResponse{}, err
	}

	if !found {
		return dto_response.MissionPersonaCompleteResponse{}, myerror.RecordNotFound("persona")
	}

	isValidKey := true
	switch req.MissionKey {
	case "education_saved":
		existingPersona.EducationSaved = true
	case "career_recommendation_tried":
		existingPersona.CareerRecommendationTired = true
	case "career_dictionary_accessed":
		existingPersona.CareerDictionaryAccessed = true
	case "career_plan_created":
		existingPersona.CareerPlanCreated = true
	case "portfolio_recorded":
		if !existingPersona.PorfolioRecorded {
			var n int64
			if err := tx.WithContext(ctx).Model(&entity.PortfolioActivity{}).
				Where("user_id = ?", existingPersona.UserID).Count(&n).Error; err != nil {
				return dto_response.MissionPersonaCompleteResponse{}, myerror.DatabaseError(err)
			}
			if n < minPortfolioActivities {
				return dto_response.MissionPersonaCompleteResponse{}, myerror.InvalidRequest(
					fmt.Errorf("Catat minimal %d kegiatan di Portofolio untuk menyelesaikan misi ini (baru %d)", minPortfolioActivities, n))
			}
		}
		existingPersona.PorfolioRecorded = true
	case "exploration_ai_used":
		existingPersona.ExplorationAIUsed = true
	case "cv_created":
		existingPersona.CVCreated = true
	case "interview_simulated":
		existingPersona.InterviewSimulated = true
	case "linkedin_optimize":
		existingPersona.LinkedinOptimaze = true
	case "internship_plan_reported":
		existingPersona.IntershipPlanReported = true
	case "profession_fit_checked":
		existingPersona.ProfessionFitChecked = true
	default:
		isValidKey = false
	}

	if !isValidKey {
		return dto_response.MissionPersonaCompleteResponse{}, errors.New("Invalid mission key")
	}

	oldPersonaType := existingPersona.PersonaType
	existingPersona.AttemptAutoUpgrade()

	updatedPersona, err := s.personaRepository.Update(ctx, tx, existingPersona)
	if err != nil {
		return dto_response.MissionPersonaCompleteResponse{}, err
	}

	userMissions := getMissionsWithStatus(updatedPersona)
	progress := calculateProgress(updatedPersona, len(userMissions))

	var transition *dto_response.PersonaTransition
	if updatedPersona.PersonaType != oldPersonaType {

		transition = &dto_response.PersonaTransition{
			From:            string(oldPersonaType),
			To:              string(updatedPersona.PersonaType),
			NewMissionCount: len(userMissions),
		}
		if updatedPersona.PersonaType == entity.Builder {
			transition.Message = "Selamat! Kamu sekarang adalah Builder. Saatnya membangun portofolio profesional!"
		} else if updatedPersona.PersonaType == entity.Achiever {
			transition.Message = "Selamat! Kamu sekarang adalah The Achiever. Yuk mulai persiapkan kebutuhan untuk melamar kerja dan menghadapi tahapan seleksi dengan maksimal."
		}
	}

	return dto_response.MissionPersonaCompleteResponse{
		UserID:      updatedPersona.UserID.String(),
		MissionKey:  req.MissionKey,
		IsCompleted: true,
		Progress:    progress,
		Transition:  transition,
	}, nil
}

func personaTypeDescription(personaType entity.PersonaType) string {
	switch personaType {
	case entity.Pathfinder:
		return dto_request.DescriptionPathfinder
	case entity.Builder:
		return dto_request.DescriptionBuilder
	case entity.Achiever:
		return dto_request.DescriptionAchiever
	default:
		return "Unknown"
	}
}

const (
	maxCareerAspirations   = 3
	maxCareerAspirationLen = 100
)

// cleanAspirations trims each entry, drops empty ones and enforces the
// questionnaire's limits: at most 3 professions of at most 100 characters.
func cleanAspirations(raw []string) ([]string, error) {
	out := []string{}
	for _, a := range raw {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if len([]rune(a)) > maxCareerAspirationLen {
			return nil, fmt.Errorf("career_aspirations: each entry is at most %d characters", maxCareerAspirationLen)
		}
		out = append(out, a)
	}
	if len(out) > maxCareerAspirations {
		return nil, fmt.Errorf("career_aspirations: at most %d entries", maxCareerAspirations)
	}
	return out, nil
}

func aspirationsOf(p entity.Persona) []string {
	out := []string{}
	if len(p.CareerAspirations) > 0 {
		_ = json.Unmarshal(p.CareerAspirations, &out)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func determinePersonaType(req dto_request.CreatePersonaRequest) entity.PersonaType {
	if *req.HasCareerGoal && *req.BuildingPortofolio && *req.InRecruitmentProcess {
		return entity.Achiever
	}
	if !*req.HasCareerGoal && !*req.BuildingPortofolio && !*req.InRecruitmentProcess {
		return entity.Pathfinder
	}
	return entity.Builder
}

// missionStatus is every mission's state by key, including missions the
// app shows that are not in staticMissions (profession_fit_checked).
func missionStatus(p entity.Persona) map[string]bool {
	return map[string]bool{
		"education_saved":             p.EducationSaved,
		"career_recommendation_tried": p.CareerRecommendationTired,
		"career_dictionary_accessed":  p.CareerDictionaryAccessed,
		"career_plan_created":         p.CareerPlanCreated,
		"portfolio_recorded":          p.PorfolioRecorded,
		"exploration_ai_used":         p.ExplorationAIUsed,
		"cv_created":                  p.CVCreated,
		"interview_simulated":         p.InterviewSimulated,
		"linkedin_optimize":           p.LinkedinOptimaze,
		"internship_plan_reported":    p.IntershipPlanReported,
		"profession_fit_checked":      p.ProfessionFitChecked,
	}
}

func getMissionsWithStatus(p entity.Persona) []dto_response.PersonaMission {
	var limit int
	switch p.PersonaType {
	case entity.Pathfinder:
		limit = missionLimitPathfinder
	case entity.Builder:
		limit = missionLimitBuilder
	case entity.Achiever:
		limit = missionLimitAchiever
	default:
		return []dto_response.PersonaMission{}
	}

	statusMap := missionStatus(p)

	templateSlice := staticMissions[:limit]

	result := make([]dto_response.PersonaMission, len(templateSlice))

	for i, m := range templateSlice {
		result[i] = m
		result[i].IsCompleted = statusMap[m.Key]
	}

	return result
}

func getNextPersona(userPersonaType entity.PersonaType) entity.PersonaType {
	switch userPersonaType {
	case entity.Pathfinder:
		return entity.Builder
	case entity.Builder:
		return entity.Achiever
	default:
		return entity.Achiever
	}
}

func calculateProgress(p entity.Persona, totalMissions int) dto_response.PersonaProgress {
	completedCount := countCompletedMissions(p)

	percentage := 0.0
	if totalMissions > 0 {
		percentage = (float64(completedCount) / float64(totalMissions)) * 100
		percentage = math.Round(percentage*100) / 100
	}

	return dto_response.PersonaProgress{
		CompletedMissions: completedCount,
		TotalMissions:     totalMissions,
		Percentage:        percentage,
		CurrentPhase:      string(p.PersonaType),
		NextPersona:       string(getNextPersona(p.PersonaType)),
	}
}

func countCompletedMissions(p entity.Persona) int {
	count := 0
	if p.EducationSaved {
		count++
	}
	if p.CareerRecommendationTired {
		count++
	}
	if p.CareerDictionaryAccessed {
		count++
	}
	if p.CareerPlanCreated {
		count++
	}
	if p.PorfolioRecorded {
		count++
	}
	if p.ExplorationAIUsed {
		count++
	}
	if p.CVCreated {
		count++
	}
	if p.InterviewSimulated {
		count++
	}
	if p.LinkedinOptimaze {
		count++
	}
	if p.IntershipPlanReported {
		count++
	}
	return count
}
