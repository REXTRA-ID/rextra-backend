package middleware

import (
	"errors"
	myerror "rextra-backend/internal/pkg/error"
	myjwt "rextra-backend/internal/pkg/jwt"
	"rextra-backend/internal/pkg/response"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	MESSAGE_FAILED_VERIFY_TOKEN = "failed to verify token"
	MESSAGE_USER_NOT_AUTHORIZED = "user not authorized"
	MESSAGE_API_IS_LOCKED       = "api is now locked"
)

func (m Middleware) Authenticate() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		authHeader := ctx.GetHeader("Authorization")
		if authHeader == "" {
			res := response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken())
			res.SendWithAbort(ctx)
			return
		}

		if !strings.Contains(authHeader, "Bearer ") {
			res := response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken())
			res.SendWithAbort(ctx)
			return
		}

		authHeader = strings.Replace(authHeader, "Bearer ", "", -1)

		idToken, err := myjwt.GetPayloadInsideToken(authHeader)
		if err != nil {
			// Expired, malformed or forged: the client must log in again either way.
			res := response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken())
			res.SendWithAbort(ctx)
			return
		}

		// Email-link tokens (verify, reset password) must not work as login tokens.
		// Access tokens issued before the purpose claim existed have none; still accept those.
		if purpose := idToken[myjwt.ClaimPurpose]; purpose != "" && purpose != myjwt.PurposeAccess {
			res := response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken())
			res.SendWithAbort(ctx)
			return
		}

		// A token outlives its account by up to a week; a deleted user must not
		// be able to write new rows with it.
		if m.lookupRole != nil {
			if _, err := m.lookupRole(ctx.Request.Context(), idToken["user_id"]); err != nil {
				failure := myerror.DatabaseError(err)
				if errors.Is(err, gorm.ErrRecordNotFound) {
					failure = myerror.InvalidToken()
				}
				response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, failure).SendWithAbort(ctx)
				return
			}
		}

		// Tokens issued before the session claim existed have none; they run out
		// within a week.
		if sid := idToken[myjwt.ClaimSession]; sid != "" && m.lookupSession != nil {
			active, err := m.lookupSession(ctx.Request.Context(), sid, idToken["user_id"])
			if err != nil {
				response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.DatabaseError(err)).SendWithAbort(ctx)
				return
			}
			if !active {
				response.NewFailed(MESSAGE_FAILED_VERIFY_TOKEN, myerror.InvalidToken()).SendWithAbort(ctx)
				return
			}
		}

		ctx.Set("token", authHeader)
		ctx.Request = ctx.Request.WithContext(myjwt.ContextWithToken(ctx.Request.Context(), authHeader))
		ctx.Set("payload", idToken)
		ctx.Set("user_id", idToken["user_id"])
		ctx.Set("session_id", idToken[myjwt.ClaimSession])
		ctx.Set("email", idToken["email"])
		ctx.Set("role", idToken["role"])
		ctx.Set("membership", idToken["membership"])
		ctx.Next()
	}
}
