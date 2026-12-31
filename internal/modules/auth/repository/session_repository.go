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
		// EndAll signs the user out everywhere and stops notifications to those phones.
		EndAll(ctx context.Context, tx *gorm.DB, userID string) error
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

func (r *sessionRepository) EndAll(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		tx = r.db
	}
	tx = tx.WithContext(ctx)

	if err := tx.Model(&entity.SessionToken{}).Where("user_id = ?", userID).
		Updates(map[string]any{"is_active": false, "deleted_at": time.Now()}).Error; err != nil {
		return err
	}
	return tx.Where("user_id = ?", userID).Delete(&entity.PushDevice{}).Error
}
