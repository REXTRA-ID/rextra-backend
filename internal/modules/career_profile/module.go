package careerprofile

import (
	"net/http"
	"os"
	"strconv"
	"time"

	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/access"
	personaRepo "rextra-backend/internal/modules/persona/repository"
	personaService "rextra-backend/internal/modules/persona/service"
	"rextra-backend/internal/modules/token/expiry"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// InitModule reads AI_BACKEND_URL (unset: every route answers 503) and
// AI_TIMEOUT_SECONDS (default 120).
func InitModule(server *gin.Engine, db *gorm.DB, mw middleware.Middleware) {
	var ai AIClient
	if base := os.Getenv("AI_BACKEND_URL"); base != "" {
		ai = NewHTTPAIClient(base, timeoutFromEnv())
	}
	personas := personaService.NewPersona(personaRepo.NewPersona(db), db)
	Register(server, NewController(ai, personas), mw.Authenticate(), mw.OnlyAllow("USER"), access.Guard(db), expireTokens(db))
}

// expireTokens takes ended membership tokens out of the wallet before a
// request that may spend tokens reaches the AI service.
func expireTokens(db *gorm.DB) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if ctx.Request.Method != http.MethodGet {
			if id, err := utils.GetUserIdFromCtx(ctx); err == nil {
				if uid, err := uuid.Parse(id); err == nil {
					_ = expiry.Sync(ctx.Request.Context(), db, uid, time.Now().UTC())
				}
			}
		}
		ctx.Next()
	}
}

func timeoutFromEnv() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("AI_TIMEOUT_SECONDS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return DefaultAITimeout
}
