package middleware

import (
	"errors"

	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// OnlyAllow lets the request through only if the user's role is one of roles.
// It must run after Authenticate. The role is read from the database, not from
// the token, so a demoted or deleted admin loses access right away instead of
// when the token expires.
func (m Middleware) OnlyAllow(roles ...string) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		userID := ctx.GetString("user_id")
		if userID == "" {
			response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken()).SendWithAbort(ctx)
			return
		}

		user, err := m.lookupUser(ctx.Request.Context(), userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken()).SendWithAbort(ctx)
				return
			}
			response.NewFailed("forbidden", myerror.DatabaseError(err)).SendWithAbort(ctx)
			return
		}

		role := string(user.Role)
		for _, allowed := range roles {
			if role == allowed {
				ctx.Set("role", role)
				ctx.Next()
				return
			}
		}

		response.NewFailed("forbidden", myerror.RoleNotAllowed()).SendWithAbort(ctx)
	}
}

// OnlyAdmin ensures only ADMIN role can access the route.
// Equivalent to OnlyAllow("ADMIN").
func (m Middleware) OnlyAdmin() gin.HandlerFunc {
	return m.OnlyAllow("ADMIN")
}

// OnlyUser ensures only USER role can access the route.
// Equivalent to OnlyAllow("USER").
func (m Middleware) OnlyUser() gin.HandlerFunc {
	return m.OnlyAllow("USER")
}
