package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/weblink"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const dateLayout = "2006-01-02"

// latestIndonesianZone is WIT (UTC+9), the Indonesian time zone that reaches
// a new day first. Judging "today" there never rejects an end date that is
// already today for a user anywhere in Indonesia.
var latestIndonesianZone = time.FixedZone("WIT", 9*60*60)

var (
	validStatuses = map[string]bool{"completed": true, "ongoing": true, "planned": true}

	// ActivityCategories are the categories a portfolio entry may have.
	ActivityCategories = []string{
		"Organisasi Intra Kampus", "Organisasi Ekstra Kampus", "Kepanitiaan",
		"Magang", "Studi Independen", "Proyek", "Kursus / Pelatihan",
		"Sertifikasi", "Lomba", "Relawan",
	}
)

type (
	PortfolioService interface {
		ListSemesters(ctx context.Context, userID string) ([]dto_response.PortfolioSemester, error)
		CreateSemester(ctx context.Context, userID string, req dto_request.PortfolioSemesterRequest) (dto_response.PortfolioSemester, error)
		GetSemester(ctx context.Context, userID, id string) (dto_response.PortfolioSemester, error)
		UpdateSemester(ctx context.Context, userID, id string, req dto_request.PortfolioSemesterRequest) (dto_response.PortfolioSemester, error)
		DeleteSemester(ctx context.Context, userID, id string) error
		CreateActivity(ctx context.Context, userID, semesterID string, req dto_request.PortfolioActivityRequest) (dto_response.PortfolioActivity, error)
		GetActivity(ctx context.Context, userID, id string) (dto_response.PortfolioActivity, error)
		UpdateActivity(ctx context.Context, userID, id string, req dto_request.PortfolioActivityRequest) (dto_response.PortfolioActivity, error)
		DeleteActivity(ctx context.Context, userID, id string) error
	}
	portfolioService struct{ db *gorm.DB }
)

func NewPortfolio(db *gorm.DB) PortfolioService { return &portfolioService{db: db} }

func invalid(format string, a ...any) error {
	return myerror.InvalidRequest(fmt.Errorf(format, a...))
}

func validateSemester(req dto_request.PortfolioSemesterRequest) error {
	if req.Semester < 1 || req.Semester > 14 {
		return invalid("semester: must be between 1 and 14")
	}
	if !validStatuses[req.Status] {
		return invalid("status: must be completed, ongoing or planned")
	}
	return nil
}

func text(field, v string, max int, required bool) (string, error) {
	v = strings.TrimSpace(v)
	if required && v == "" {
		return "", invalid("%s: required", field)
	}
	if utf8.RuneCountInString(v) > max {
		return "", invalid("%s: at most %d characters", field, max)
	}
	return v, nil
}

const (
	maxSkillTags     = 10
	maxSkillTagRunes = 100
)

func skillTags(in []string) ([]string, error) {
	out, seen := []string{}, map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		key := strings.ToLower(v)
		if v == "" || seen[key] {
			continue
		}
		if utf8.RuneCountInString(v) > maxSkillTagRunes {
			return nil, invalid("nama skill maksimal %d karakter", maxSkillTagRunes)
		}
		seen[key] = true
		out = append(out, v)
	}
	if len(out) > maxSkillTags {
		return nil, invalid("skill maksimal %d per kegiatan", maxSkillTags)
	}
	return out, nil
}

func applyActivity(a *entity.PortfolioActivity, req dto_request.PortfolioActivityRequest) error {
	var err error
	if a.Name, err = text("name", req.Name, 150, true); err != nil {
		return err
	}
	category := strings.TrimSpace(req.Category)
	ok := false
	for _, c := range ActivityCategories {
		ok = ok || c == category
	}
	if !ok {
		return invalid("category: unknown category")
	}
	a.Category = category
	if a.Role, err = text("role", req.Role, 100, true); err != nil {
		return err
	}
	if a.Activities, err = text("activities", req.Activities, 1000, false); err != nil {
		return err
	}
	if a.Outcomes, err = text("outcomes", req.Outcomes, 1000, false); err != nil {
		return err
	}
	if req.Organization != nil {
		if a.Organization, err = text("organization", *req.Organization, 150, false); err != nil {
			return err
		}
	}
	if req.Location != nil {
		if a.Location, err = text("location", *req.Location, 100, false); err != nil {
			return err
		}
	}
	if req.ProofLink != nil {
		if a.ProofLink, err = weblink.Normalize(*req.ProofLink); err != nil {
			return invalid("proof_link: %s", err.Error())
		}
	}
	if req.Skills != nil {
		if a.Skills, err = skillTags(*req.Skills); err != nil {
			return err
		}
	}
	start, err := time.Parse(dateLayout, strings.TrimSpace(req.StartDate))
	if err != nil {
		return invalid("start_date: use YYYY-MM-DD")
	}
	a.StartDate = start
	a.IsFinished = req.IsFinished
	a.EndDate = nil
	if end := strings.TrimSpace(req.EndDate); end != "" {
		t, err := time.Parse(dateLayout, end)
		if err != nil {
			return invalid("end_date: use YYYY-MM-DD")
		}
		if t.Before(start) {
			return invalid("end_date: must not be before start_date")
		}
		a.EndDate = &t
	}
	if a.IsFinished && a.EndDate == nil {
		return invalid("end_date: required when the activity is finished")
	}
	if a.IsFinished {
		today, _ := time.Parse(dateLayout, time.Now().In(latestIndonesianZone).Format(dateLayout))
		if a.EndDate.After(today) {
			return invalid("end_date: a finished activity cannot end after today")
		}
	}
	return nil
}

func semesterResponse(s entity.PortfolioSemester, count int) dto_response.PortfolioSemester {
	return dto_response.PortfolioSemester{ID: s.ID.String(), Semester: s.Semester, Status: s.Status, ActivityCount: count}
}

func activityResponse(a entity.PortfolioActivity) dto_response.PortfolioActivity {
	var end *string
	if a.EndDate != nil {
		v := a.EndDate.Format(dateLayout)
		end = &v
	}
	return dto_response.PortfolioActivity{
		ID: a.ID.String(), SemesterID: a.SemesterID.String(), Name: a.Name,
		Category: a.Category, IsFinished: a.IsFinished,
		StartDate: a.StartDate.Format(dateLayout), EndDate: end,
		Role: a.Role, Activities: a.Activities, Outcomes: a.Outcomes,
		Organization: a.Organization, Location: a.Location, ProofLink: a.ProofLink, Skills: append([]string{}, a.Skills...),
	}
}

func notFound(item string, err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return myerror.RecordNotFound(item)
	}
	return myerror.DatabaseError(err)
}

func (s *portfolioService) findSemester(ctx context.Context, userID, id string) (entity.PortfolioSemester, error) {
	var sem entity.PortfolioSemester
	sid, err := uuid.Parse(id)
	if err != nil {
		return sem, myerror.RecordNotFound("portfolio semester")
	}
	if err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", sid, userID).First(&sem).Error; err != nil {
		return sem, notFound("portfolio semester", err)
	}
	return sem, nil
}

func (s *portfolioService) findActivity(ctx context.Context, userID, id string) (entity.PortfolioActivity, error) {
	var act entity.PortfolioActivity
	aid, err := uuid.Parse(id)
	if err != nil {
		return act, myerror.RecordNotFound("portfolio activity")
	}
	if err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", aid, userID).First(&act).Error; err != nil {
		return act, notFound("portfolio activity", err)
	}
	return act, nil
}

func (s *portfolioService) ListSemesters(ctx context.Context, userID string) ([]dto_response.PortfolioSemester, error) {
	var rows []struct {
		entity.PortfolioSemester
		ActivityCount int
	}
	err := s.db.WithContext(ctx).Model(&entity.PortfolioSemester{}).
		Select("portfolio_semesters.*, (SELECT COUNT(*) FROM portfolio_activities a WHERE a.semester_id = portfolio_semesters.id) AS activity_count").
		Where("user_id = ?", userID).Order("semester ASC").Scan(&rows).Error
	if err != nil {
		return nil, myerror.DatabaseError(err)
	}
	out := make([]dto_response.PortfolioSemester, 0, len(rows))
	for _, r := range rows {
		out = append(out, semesterResponse(r.PortfolioSemester, r.ActivityCount))
	}
	return out, nil
}

func (s *portfolioService) CreateSemester(ctx context.Context, userID string, req dto_request.PortfolioSemesterRequest) (dto_response.PortfolioSemester, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return dto_response.PortfolioSemester{}, myerror.InvalidRequest(err)
	}
	if err := validateSemester(req); err != nil {
		return dto_response.PortfolioSemester{}, err
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&entity.PortfolioSemester{}).
		Where("user_id = ? AND semester = ?", uid, req.Semester).Count(&count).Error; err != nil {
		return dto_response.PortfolioSemester{}, myerror.DatabaseError(err)
	}
	if count > 0 {
		return dto_response.PortfolioSemester{}, myerror.RecordAlreadyExist("portfolio semester")
	}
	sem := entity.PortfolioSemester{UserID: uid, Semester: req.Semester, Status: req.Status}
	if err := s.db.WithContext(ctx).Create(&sem).Error; err != nil {
		return dto_response.PortfolioSemester{}, myerror.DatabaseError(err)
	}
	return semesterResponse(sem, 0), nil
}

func (s *portfolioService) GetSemester(ctx context.Context, userID, id string) (dto_response.PortfolioSemester, error) {
	sem, err := s.findSemester(ctx, userID, id)
	if err != nil {
		return dto_response.PortfolioSemester{}, err
	}
	var acts []entity.PortfolioActivity
	if err := s.db.WithContext(ctx).Where("semester_id = ?", sem.ID).Order("start_date DESC, created_at DESC").Find(&acts).Error; err != nil {
		return dto_response.PortfolioSemester{}, myerror.DatabaseError(err)
	}
	out := semesterResponse(sem, len(acts))
	out.Activities = []dto_response.PortfolioActivity{}
	for _, a := range acts {
		out.Activities = append(out.Activities, activityResponse(a))
	}
	return out, nil
}

// UpdateSemester changes only the status; the semester number is fixed.
func (s *portfolioService) UpdateSemester(ctx context.Context, userID, id string, req dto_request.PortfolioSemesterRequest) (dto_response.PortfolioSemester, error) {
	sem, err := s.findSemester(ctx, userID, id)
	if err != nil {
		return dto_response.PortfolioSemester{}, err
	}
	req.Semester = sem.Semester
	if err := validateSemester(req); err != nil {
		return dto_response.PortfolioSemester{}, err
	}
	sem.Status = req.Status
	if err := s.db.WithContext(ctx).Save(&sem).Error; err != nil {
		return dto_response.PortfolioSemester{}, myerror.DatabaseError(err)
	}
	return s.GetSemester(ctx, userID, id)
}

func (s *portfolioService) DeleteSemester(ctx context.Context, userID, id string) error {
	sem, err := s.findSemester(ctx, userID, id)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("semester_id = ?", sem.ID).Delete(&entity.PortfolioActivity{}).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		if err := tx.Delete(&sem).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		return nil
	})
}

func (s *portfolioService) CreateActivity(ctx context.Context, userID, semesterID string, req dto_request.PortfolioActivityRequest) (dto_response.PortfolioActivity, error) {
	sem, err := s.findSemester(ctx, userID, semesterID)
	if err != nil {
		return dto_response.PortfolioActivity{}, err
	}
	act := entity.PortfolioActivity{SemesterID: sem.ID, UserID: sem.UserID}
	if err := applyActivity(&act, req); err != nil {
		return dto_response.PortfolioActivity{}, err
	}
	if err := s.db.WithContext(ctx).Create(&act).Error; err != nil {
		return dto_response.PortfolioActivity{}, myerror.DatabaseError(err)
	}
	return activityResponse(act), nil
}

func (s *portfolioService) GetActivity(ctx context.Context, userID, id string) (dto_response.PortfolioActivity, error) {
	act, err := s.findActivity(ctx, userID, id)
	if err != nil {
		return dto_response.PortfolioActivity{}, err
	}
	return activityResponse(act), nil
}

func (s *portfolioService) UpdateActivity(ctx context.Context, userID, id string, req dto_request.PortfolioActivityRequest) (dto_response.PortfolioActivity, error) {
	act, err := s.findActivity(ctx, userID, id)
	if err != nil {
		return dto_response.PortfolioActivity{}, err
	}
	if err := applyActivity(&act, req); err != nil {
		return dto_response.PortfolioActivity{}, err
	}
	// An AI review may be running: its result and count are not this form's to write.
	if err := s.db.WithContext(ctx).Omit("Review", "ReviewsUsed").Save(&act).Error; err != nil {
		return dto_response.PortfolioActivity{}, myerror.DatabaseError(err)
	}
	return activityResponse(act), nil
}

func (s *portfolioService) DeleteActivity(ctx context.Context, userID, id string) error {
	act, err := s.findActivity(ctx, userID, id)
	if err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Delete(&act).Error; err != nil {
		return myerror.DatabaseError(err)
	}
	return nil
}
