package repository

import (
	"context"
	"strings"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ProfessionFilters struct {
	Search         string
	MainCategoryID *int64
	SubCategoryID  *int64
}

type (
	ProfessionRepository interface {
		List(ctx context.Context, filters ProfessionFilters, limit, offset int) ([]entity.Profession, int64, error)
		GetBySlug(ctx context.Context, slug string) (entity.Profession, error)
		Popularity(ctx context.Context, professions []entity.Profession) (map[int64]ProfessionPopularity, error)
		LatestUserRiasecCode(ctx context.Context, userID uuid.UUID) (string, bool, error)
	}

	professionRepository struct {
		db *gorm.DB
	}
)

func NewProfession(db *gorm.DB) ProfessionRepository {
	return &professionRepository{db: db}
}

func (r *professionRepository) List(ctx context.Context, filters ProfessionFilters, limit, offset int) ([]entity.Profession, int64, error) {
	query := r.db.WithContext(ctx).Model(&entity.Profession{})

	query = applyProfessionFilters(query, filters)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var professions []entity.Profession
	if err := query.
		Preload("MainCategory").
		Preload("SubCategory").
		Order("professions.name ASC").
		Limit(limit).
		Offset(offset).
		Find(&professions).Error; err != nil {
		return nil, 0, err
	}

	return professions, total, nil
}

func (r *professionRepository) GetBySlug(ctx context.Context, slug string) (entity.Profession, error) {
	var profession entity.Profession
	if err := r.db.WithContext(ctx).
		Preload("MainCategory").
		Preload("SubCategory").
		Preload("RiasecCode").
		Where("slug = ?", slug).
		Take(&profession).Error; err != nil {
		return entity.Profession{}, err
	}
	return profession, nil
}

// ProfessionPopularity is what the Kamus Karier cards show: how many students
// put the profession in a Rencana Karier, and how many marked it a favourite.
type ProfessionPopularity struct {
	PlanCount     int64
	FavoriteCount int64
}

// Popularity counts, per profession, the distinct users whose career plans
// list it as a target position (matched by name, case and spacing ignored,
// because a plan stores positions as text) and the users who favourited it.
// Professions with neither are absent from the map, which reads as zero.
func (r *professionRepository) Popularity(ctx context.Context, professions []entity.Profession) (map[int64]ProfessionPopularity, error) {
	result := make(map[int64]ProfessionPopularity, len(professions))
	if len(professions) == 0 {
		return result, nil
	}
	ids := make([]int64, len(professions))
	for i, p := range professions {
		ids[i] = p.ID
	}

	var rows []struct {
		ID            int64
		PlanCount     int64
		FavoriteCount int64
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT p.id,
			(SELECT COUNT(DISTINCT cp.user_id) FROM career_plans cp
			 WHERE EXISTS (SELECT 1 FROM jsonb_array_elements_text(cp.target_positions) AS pos(name)
			               WHERE LOWER(TRIM(pos.name)) = LOWER(TRIM(p.name)))) AS plan_count,
			(SELECT COUNT(*) FROM user_favorite_professions f WHERE f.profession_id = p.id) AS favorite_count
		FROM professions p
		WHERE p.id IN ?`, ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.PlanCount > 0 || row.FavoriteCount > 0 {
			result[row.ID] = ProfessionPopularity{PlanCount: row.PlanCount, FavoriteCount: row.FavoriteCount}
		}
	}
	return result, nil
}

// LatestUserRiasecCode returns the RIASEC code of the student's most recent
// Kenali Diri result; ok is false when the student has none yet.
func (r *professionRepository) LatestUserRiasecCode(ctx context.Context, userID uuid.UUID) (string, bool, error) {
	var codes []string
	err := r.db.WithContext(ctx).Raw(`
		SELECT rc.riasec_code
		FROM riasec_results rr
		JOIN careerprofile_test_sessions s ON s.id = rr.test_session_id
		JOIN riasec_codes rc ON rc.id = rr.riasec_code_id
		WHERE s.user_id = ?
		ORDER BY rr.calculated_at DESC, rr.id DESC
		LIMIT 1`, userID).Scan(&codes).Error
	if err != nil || len(codes) == 0 {
		return "", false, err
	}
	return codes[0], true, nil
}

func applyProfessionFilters(query *gorm.DB, filters ProfessionFilters) *gorm.DB {
	if filters.MainCategoryID != nil {
		query = query.Where("professions.main_category_id = ?", *filters.MainCategoryID)
	}
	if filters.SubCategoryID != nil {
		query = query.Where("professions.sub_category_id = ?", *filters.SubCategoryID)
	}
	if filters.Search != "" {
		keyword := "%" + strings.ToLower(filters.Search) + "%"
		query = query.Where(
			"LOWER(professions.name) LIKE ? OR professions.id IN (SELECT profession_id FROM profession_aliases WHERE LOWER(alias_name) LIKE ?)",
			keyword, keyword,
		)
	}
	return query
}
