package careerprofile

import (
	"os"
	"strconv"
	"time"

	"rextra-backend/internal/middleware"
	personaRepo "rextra-backend/internal/modules/persona/repository"
	personaService "rextra-backend/internal/modules/persona/service"

	"github.com/gin-gonic/gin"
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
	Register(server, NewController(ai, personas), mw.Authenticate(), mw.OnlyAllow("USER"))
}

func timeoutFromEnv() time.Duration {
	if n, err := strconv.Atoi(os.Getenv("AI_TIMEOUT_SECONDS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return DefaultAITimeout
}
