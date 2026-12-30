package portfolio_profile

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxHeadline = 120

type (
	// Settings is what the user chooses to share.
	Settings struct {
		Enabled       bool     `json:"enabled"`
		Headline      string   `json:"headline"`
		ShowEducation bool     `json:"show_education"`
		ShowLinks     bool     `json:"show_links"`
		ShowProof     bool     `json:"show_proof"`
		ActivityIDs   []string `json:"activity_ids"`
	}

	// PublicSettings adds the link and whether the user may share at all:
	// allowed, birth_date_required or age_restricted.
	PublicSettings struct {
		Settings
		Access entity.AIAccess `json:"access"`
		// URL is empty until the page has been shared once.
		URL string `json:"url"`
		// Activities is everything the user can choose from.
		Activities []PublicActivity `json:"activities"`
	}

	PublicActivity struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Role     string `json:"role"`
		Period   string `json:"period"`
		HasProof bool   `json:"has_proof"`
	}
)

func newCode() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the system has no randomness; a guessable link is worse
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func publicURL(code string) string {
	return strings.TrimRight(os.Getenv("APP_URL"), "/") + "/p/" + code
}

func (s *Service) user(ctx context.Context, id uuid.UUID) (entity.User, error) {
	var u entity.User
	err := s.db.WithContext(ctx).Take(&u, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return u, myerror.RecordNotFound("user")
	}
	return u, dbError(err)
}

func (s *Service) Public(ctx context.Context, userID uuid.UUID) (PublicSettings, error) {
	u, err := s.user(ctx, userID)
	if err != nil {
		return PublicSettings{}, err
	}
	out := PublicSettings{Access: u.AIAccess(s.now()), Activities: []PublicActivity{}}
	var activities []entity.PortfolioActivity
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("start_date DESC, created_at DESC").Find(&activities).Error; err != nil {
		return PublicSettings{}, dbError(err)
	}
	for _, a := range activities {
		out.Activities = append(out.Activities, PublicActivity{ID: a.ID.String(), Name: a.Name, Role: a.Role, Period: activityPeriod(a), HasProof: a.ProofLink != ""})
	}
	var p entity.PublicProfile
	err = s.db.WithContext(ctx).Take(&p, "user_id = ?", userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		out.Settings = Settings{ShowEducation: true, ShowLinks: true, ActivityIDs: []string{}}
		return out, nil
	}
	if err != nil {
		return PublicSettings{}, dbError(err)
	}
	out.Settings = Settings{Enabled: p.Enabled, Headline: p.Headline, ShowEducation: p.ShowEducation, ShowLinks: p.ShowLinks,
		ShowProof: p.ShowProof, ActivityIDs: append([]string{}, p.ActivityIDs...)}
	out.URL = publicURL(p.Code)
	return out, nil
}

// adult refuses sharing below 18 (the user's decision, 2026-12-30). It is the
// same age rule as the AI features.
func (s *Service) adult(u *entity.User) error {
	switch u.AIAccess(s.now()) {
	case entity.AIAllowed:
		return nil
	case entity.AIBirthDateRequired:
		return myerror.New("Isi tanggal lahirmu dulu untuk membagikan profil.", myerror.Error_RoleNotAllowed)
	default:
		return myerror.New("Profil publik hanya untuk usia 18 tahun ke atas.", myerror.Error_RoleNotAllowed)
	}
}

func (s *Service) SavePublic(ctx context.Context, userID uuid.UUID, in Settings) (PublicSettings, error) {
	u, err := s.user(ctx, userID)
	if err != nil {
		return PublicSettings{}, err
	}
	// Turning the page off always works.
	if in.Enabled {
		if err := s.adult(&u); err != nil {
			return PublicSettings{}, err
		}
	}
	in.Headline = strings.Join(strings.Fields(in.Headline), " ")
	if utf8.RuneCountInString(in.Headline) > maxHeadline {
		return PublicSettings{}, myerror.InvalidRequest(fmt.Errorf("kalimat pembuka maksimal %d karakter", maxHeadline))
	}
	ids := []string{}
	if len(in.ActivityIDs) > 0 {
		// Only the user's own; a deleted activity drops out without an error.
		wanted := []uuid.UUID{}
		for _, raw := range in.ActivityIDs {
			id, err := uuid.Parse(raw)
			if err != nil {
				return PublicSettings{}, myerror.InvalidRequest(errors.New("kegiatan tidak dikenal"))
			}
			wanted = append(wanted, id)
		}
		if err := s.db.WithContext(ctx).Model(&entity.PortfolioActivity{}).Where("user_id = ? AND id IN ?", userID, wanted).
			Order("start_date DESC, created_at DESC").Pluck("id", &ids).Error; err != nil {
			return PublicSettings{}, dbError(err)
		}
	}
	p := entity.PublicProfile{UserID: userID, Code: newCode(), Enabled: in.Enabled, Headline: in.Headline,
		ShowEducation: in.ShowEducation, ShowLinks: in.ShowLinks, ShowProof: in.ShowProof, ActivityIDs: ids}
	// The code of an existing page stays, so a shared link keeps working.
	err = s.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "headline", "show_education", "show_links", "show_proof", "activity_ids", "updated_at"}),
	}).Create(&p).Error
	if err != nil {
		return PublicSettings{}, dbError(err)
	}
	return s.Public(ctx, userID)
}

// NewLink replaces the code: the old link stops working.
func (s *Service) NewLink(ctx context.Context, userID uuid.UUID) (PublicSettings, error) {
	res := s.db.WithContext(ctx).Model(&entity.PublicProfile{}).Where("user_id = ?", userID).Update("code", newCode())
	if res.Error != nil {
		return PublicSettings{}, dbError(res.Error)
	}
	if res.RowsAffected == 0 {
		return PublicSettings{}, myerror.RecordNotFound("public profile")
	}
	return s.Public(ctx, userID)
}
