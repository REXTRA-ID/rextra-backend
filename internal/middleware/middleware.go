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
	}
}
