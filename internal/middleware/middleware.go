package middleware

import (
	"context"

	"rextra-backend/internal/entity"

	"gorm.io/gorm"
)

type Middleware struct {
	db *gorm.DB

	// lookupUser returns the user's current role and birth date from the
	// database, or gorm.ErrRecordNotFound once the account is deleted. It is a
	// field so tests can replace it without a database.
	lookupUser func(ctx context.Context, userID string) (entity.User, error)

	// lookupSession reports whether this login of the user has not ended.
	lookupSession func(ctx context.Context, sessionID, userID string) (bool, error)
}

func New(db *gorm.DB) Middleware {
	return Middleware{
		db: db,
		lookupUser: func(ctx context.Context, userID string) (entity.User, error) {
			var user entity.User
			err := db.WithContext(ctx).Select("role", "birth_date").Where("id = ?", userID).Take(&user).Error
			return user, err
		},
		lookupSession: func(ctx context.Context, sessionID, userID string) (bool, error) {
			var n int64
			err := db.WithContext(ctx).Model(&entity.SessionToken{}).
				Where("id = ? AND user_id = ? AND is_active", sessionID, userID).Count(&n).Error
			return n > 0, err
		},
	}
}
