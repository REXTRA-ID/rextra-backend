package repository

import (
	"context"
	"rextra-backend/internal/entity"
	"time"

	"gorm.io/gorm"
)

type (
	SessionRepository interface {
		Create(ctx context.Context, tx *gorm.DB, session entity.SessionToken) (entity.SessionToken, error)
		// End signs the user out of the login with this id or refresh token.
		End(ctx context.Context, userID, sessionID, refreshToken string) error
	}

	sessionRepository struct {
		db *gorm.DB
	}
)

func NewSession(db *gorm.DB) SessionRepository {
	return &sessionRepository{db}
}

func (r *sessionRepository) Create(ctx context.Context, tx *gorm.DB, session entity.SessionToken) (entity.SessionToken, error) {
	if tx == nil {
		tx = r.db
	}

	if err := tx.WithContext(ctx).Create(&session).Error; err != nil {
		return session, err
	}

	return session, nil
}

func (r *sessionRepository) End(ctx context.Context, userID, sessionID, refreshToken string) error {
	return r.db.WithContext(ctx).Model(&entity.SessionToken{}).
		Where("user_id = ? AND (id::text = ? OR token = ?)", userID, sessionID, refreshToken).
		Updates(map[string]any{"is_active": false, "deleted_at": time.Now()}).Error
}
