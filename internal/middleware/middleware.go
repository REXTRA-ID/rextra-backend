package middleware

import (
	"context"

	"rextra-backend/internal/entity"

	"gorm.io/gorm"
)

type Middleware struct {
	db *gorm.DB

	// lookupRole returns the user's current role from the database, or
	// gorm.ErrRecordNotFound once the account is deleted. It is a
	// field so tests can replace it without a database.
	lookupRole func(ctx context.Context, userID string) (string, error)

	// lookupSession reports whether this login of the user has not ended.
	lookupSession func(ctx context.Context, sessionID, userID string) (bool, error)
}

func New(db *gorm.DB) Middleware {
	return Middleware{
		db: db,
		lookupRole: func(ctx context.Context, userID string) (string, error) {
			var user entity.User
			if err := db.WithContext(ctx).Select("role").Where("id = ?", userID).Take(&user).Error; err != nil {
				return "", err
			}
			return string(user.Role), nil
		},
		lookupSession: func(ctx context.Context, sessionID, userID string) (bool, error) {
			var n int64
			err := db.WithContext(ctx).Model(&entity.SessionToken{}).
				Where("id = ? AND user_id = ? AND is_active", sessionID, userID).Count(&n).Error
			return n > 0, err
		},
	}
}
