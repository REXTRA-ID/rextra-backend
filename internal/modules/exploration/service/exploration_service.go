package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	portfolioSvc "rextra-backend/internal/modules/portfolio/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/weblink"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	dateLayout = "2006-01-02"
	maxStages  = 10
)

var (
	// Activity types from RFS Eksplorasi. Selection-based ones get the
	// suggested stages; the portfolio category is a suggestion when a
	// finished activity is saved to the portfolio.
	activityTypes = []dto_response.ExplorationType{
		{Name: "Kursus", Group: "Persiapan Karier", PortfolioCategory: ptr("Kursus / Pelatihan")},
		{Name: "Pelatihan", Group: "Persiapan Karier", PortfolioCategory: ptr("Kursus / Pelatihan")},
		{Name: "Bootcamp", Group: "Persiapan Karier", PortfolioCategory: ptr("Kursus / Pelatihan")},
		{Name: "Sertifikasi", Group: "Persiapan Karier", PortfolioCategory: ptr("Sertifikasi")},
		{Name: "Kompetisi", Group: "Persiapan Karier", HasSelection: true, PortfolioCategory: ptr("Lomba")},
		{Name: "Organisasi", Group: "Persiapan Karier"},
		{Name: "Kepanitiaan", Group: "Persiapan Karier", PortfolioCategory: ptr("Kepanitiaan")},
		{Name: "Relawan", Group: "Persiapan Karier", PortfolioCategory: ptr("Relawan")},
		{Name: "Proyek", Group: "Persiapan Karier", PortfolioCategory: ptr("Proyek")},
		{Name: "Magang/KP", Group: "Rekrutmen Kerja", HasSelection: true, PortfolioCategory: ptr("Magang")},
		{Name: "Program Fresh Graduate", Group: "Rekrutmen Kerja", HasSelection: true},
	}
	suggestedStages  = []string{"Pendaftaran", "Seleksi berkas", "Tes", "Wawancara", "Pengumuman"}
	activityStatuses = map[string]bool{"planned": true, "ongoing": true, "done": true, "failed": true, "canceled": true}
	stageStatuses    = map[string]bool{"waiting": true, "passed": true, "failed": true}
)

func ptr(s string) *string { return &s }

type (
	ExplorationService interface {
		Types() []dto_response.ExplorationType
		List(ctx context.Context, userID string) ([]dto_response.ExplorationActivity, error)
		Create(ctx context.Context, userID string, req dto_request.ExplorationActivityRequest) (dto_response.ExplorationActivity, error)
		Get(ctx context.Context, userID, id string) (dto_response.ExplorationActivity, error)
		Update(ctx context.Context, userID, id string, req dto_request.ExplorationActivityRequest) (dto_response.ExplorationActivity, error)
		Delete(ctx context.Context, userID, id string) error
		SaveToPortfolio(ctx context.Context, userID, id string, req dto_request.ExplorationToPortfolioRequest) (dto_response.PortfolioActivity, error)
		CatalogFilters(ctx context.Context) (dto_response.ExplorationCatalogFilters, error)
		Catalog(ctx context.Context, userID string, q dto_request.ExplorationCatalogQuery) (dto_response.ExplorationCatalogPage, error)
		CatalogItem(ctx context.Context, userID, id string) (dto_response.ExplorationCatalogItem, error)
	}
	explorationService struct {
		db  *gorm.DB
		now func() time.Time
	}
)

func New(db *gorm.DB) ExplorationService { return &explorationService{db: db, now: time.Now} }

func (s *explorationService) Types() []dto_response.ExplorationType { return activityTypes }

func invalid(format string, a ...any) error {
	return myerror.InvalidRequest(fmt.Errorf(format, a...))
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

func date(field, v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(dateLayout, v)
	if err != nil {
		return nil, invalid("%s: use YYYY-MM-DD", field)
	}
	return &t, nil
}

// apply validates req into a; it returns the stages to store, nil to keep them.
func apply(a *entity.ExplorationActivity, req dto_request.ExplorationActivityRequest) ([]entity.ExplorationStage, error) {
	var err error
	if a.Name, err = text("name", req.Name, 150, true); err != nil {
		return nil, err
	}
	a.Type = strings.TrimSpace(req.Type)
	known := false
	for _, t := range activityTypes {
		known = known || t.Name == a.Type
	}
	if !known {
		return nil, invalid("type: unknown activity type")
	}
	if a.Organizer, err = text("organizer", req.Organizer, 100, false); err != nil {
		return nil, err
	}
	if !activityStatuses[req.Status] {
		return nil, invalid("status: must be planned, ongoing, done, failed or canceled")
	}
	a.Status, a.HasSelection = req.Status, req.HasSelection
	if a.StartDate, err = date("start_date", req.StartDate); err != nil {
		return nil, err
	}
	if a.EndDate, err = date("end_date", req.EndDate); err != nil {
		return nil, err
	}
	if a.StartDate != nil && a.EndDate != nil && a.EndDate.Before(*a.StartDate) {
		return nil, invalid("end_date: must not be before start_date")
	}
	if a.Link, err = text("link", req.Link, 300, false); err != nil {
		return nil, err
	}
	if a.Link != "" {
		u, err := url.Parse(a.Link)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, invalid("link: use a web address starting with http:// or https://")
		}
	}
	if a.Notes, err = text("notes", req.Notes, 1000, false); err != nil {
		return nil, err
	}
	if req.Stages == nil {
		return nil, nil
	}
	if len(*req.Stages) > maxStages {
		return nil, invalid("stages: at most %d", maxStages)
	}
	stages := []entity.ExplorationStage{}
	for i, st := range *req.Stages {
		name, err := text(fmt.Sprintf("stages[%d].name", i), st.Name, 60, true)
		if err != nil {
			return nil, err
		}
		if !stageStatuses[st.Status] {
			return nil, invalid("stages[%d].status: must be waiting, passed or failed", i)
		}
		d, err := date(fmt.Sprintf("stages[%d].date", i), st.Date)
		if err != nil {
			return nil, err
		}
		stages = append(stages, entity.ExplorationStage{Position: i, Name: name, Date: d, Status: st.Status})
	}
	return stages, nil
}

func dateString(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format(dateLayout)
	return &v
}

func response(a entity.ExplorationActivity) dto_response.ExplorationActivity {
	out := dto_response.ExplorationActivity{
		ID: a.ID.String(), Name: a.Name, Type: a.Type, Organizer: a.Organizer, HasSelection: a.HasSelection,
		Status: a.Status, StartDate: dateString(a.StartDate), EndDate: dateString(a.EndDate),
		Link: a.Link, Notes: a.Notes, Stages: []dto_response.ExplorationStage{},
		UpdatedAt: a.UpdatedAt.UTC().Format(time.RFC3339),
	}
	for _, st := range a.Stages {
		out.Stages = append(out.Stages, dto_response.ExplorationStage{ID: st.ID.String(), Name: st.Name, Date: dateString(st.Date), Status: st.Status})
	}
	if a.PortfolioActivityID != nil {
		out.PortfolioActivityID = ptr(a.PortfolioActivityID.String())
	}
	if a.CatalogItemID != nil {
		out.CatalogItemID = ptr(a.CatalogItemID.String())
	}
	return out
}

func stagesInOrder(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }

func (s *explorationService) find(db *gorm.DB, userID, id string) (entity.ExplorationActivity, error) {
	var a entity.ExplorationActivity
	aid, err := uuid.Parse(id)
	if err != nil {
		return a, myerror.RecordNotFound("activity")
	}
	if err := db.Preload("Stages", stagesInOrder).Where("id = ? AND user_id = ?", aid, userID).First(&a).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return a, myerror.RecordNotFound("activity")
		}
		return a, myerror.DatabaseError(err)
	}
	return a, nil
}

func (s *explorationService) List(ctx context.Context, userID string) ([]dto_response.ExplorationActivity, error) {
	var rows []entity.ExplorationActivity
	if err := s.db.WithContext(ctx).Preload("Stages", stagesInOrder).Where("user_id = ?", userID).
		Order("updated_at DESC").Find(&rows).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	out := make([]dto_response.ExplorationActivity, 0, len(rows))
	for _, a := range rows {
		out = append(out, response(a))
	}
	return out, nil
}

func (s *explorationService) Create(ctx context.Context, userID string, req dto_request.ExplorationActivityRequest) (dto_response.ExplorationActivity, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return dto_response.ExplorationActivity{}, myerror.InvalidRequest(err)
	}
	a := entity.ExplorationActivity{UserID: uid}
	stages, err := apply(&a, req)
	if err != nil {
		return dto_response.ExplorationActivity{}, err
	}
	var item *entity.ExplorationCatalogItem
	if req.CatalogItemID != "" {
		if item, err = s.trackable(ctx, uid, req.CatalogItemID); err != nil {
			return dto_response.ExplorationActivity{}, err
		}
		a.CatalogItemID = &item.ID
	}
	if stages == nil && a.HasSelection {
		for i, name := range suggestedStages {
			stages = append(stages, entity.ExplorationStage{Position: i, Name: name, Status: "waiting"})
		}
		// From the catalog, the registration deadline dates the first stage.
		if item != nil {
			stages[0].Date = item.RegistrationDeadline
		}
	}
	a.Stages = stages
	if err := s.db.WithContext(ctx).Create(&a).Error; err != nil {
		return dto_response.ExplorationActivity{}, myerror.DatabaseError(err)
	}
	return s.Get(ctx, userID, a.ID.String())
}

func (s *explorationService) Get(ctx context.Context, userID, id string) (dto_response.ExplorationActivity, error) {
	a, err := s.find(s.db.WithContext(ctx), userID, id)
	if err != nil {
		return dto_response.ExplorationActivity{}, err
	}
	return response(a), nil
}

func (s *explorationService) Update(ctx context.Context, userID, id string, req dto_request.ExplorationActivityRequest) (dto_response.ExplorationActivity, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := s.find(tx, userID, id)
		if err != nil {
			return err
		}
		stages, err := apply(&a, req)
		if err != nil {
			return err
		}
		if err := tx.Omit(clause.Associations).Save(&a).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		if stages == nil {
			return nil
		}
		if err := tx.Where("activity_id = ?", a.ID).Delete(&entity.ExplorationStage{}).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		for i := range stages {
			stages[i].ActivityID = a.ID
		}
		if len(stages) > 0 {
			if err := tx.Create(&stages).Error; err != nil {
				return myerror.DatabaseError(err)
			}
		}
		return nil
	})
	if err != nil {
		return dto_response.ExplorationActivity{}, err
	}
	return s.Get(ctx, userID, id)
}

func (s *explorationService) Delete(ctx context.Context, userID, id string) error {
	a, err := s.find(s.db.WithContext(ctx), userID, id)
	if err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Select("Stages").Delete(&a).Error; err != nil {
		return myerror.DatabaseError(err)
	}
	return nil
}

// SaveToPortfolio turns a finished activity into a portfolio entry, once:
// the entry is created and linked in one transaction.
func (s *explorationService) SaveToPortfolio(ctx context.Context, userID, id string, req dto_request.ExplorationToPortfolioRequest) (dto_response.PortfolioActivity, error) {
	var out dto_response.PortfolioActivity
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		a, err := s.find(tx.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: clause.CurrentTable}}), userID, id)
		if err != nil {
			return err
		}
		if a.Status != "done" {
			return invalid("status: only a finished activity can be saved to the portfolio")
		}
		if a.PortfolioActivityID != nil {
			return myerror.RecordAlreadyExist("portfolio entry for this activity")
		}
		entry := req.PortfolioActivityRequest
		if strings.TrimSpace(entry.Organization) == "" {
			entry.Organization = a.Organizer
		}
		if strings.TrimSpace(entry.ProofLink) == "" {
			// Older activities may hold a link the portfolio would refuse;
			// it is then left out rather than blocking the save.
			if _, err := weblink.Normalize(a.Link); err == nil {
				entry.ProofLink = a.Link
			}
		}
		out, err = portfolioSvc.NewPortfolio(tx).CreateActivity(ctx, userID, req.SemesterID, entry)
		if err != nil {
			return err
		}
		pid := uuid.MustParse(out.ID)
		return tx.Model(&entity.ExplorationActivity{}).Where("id = ?", a.ID).Update("portfolio_activity_id", pid).Error
	})
	return out, err
}
