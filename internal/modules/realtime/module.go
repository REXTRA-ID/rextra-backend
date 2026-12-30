package realtime

import (
	"context"
	"errors"
	"log"

	"rextra-backend/internal/middleware"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type tokenIssuer interface {
	CustomToken(ctx context.Context, uid string) (string, error)
}

type session struct {
	Enabled   bool   `json:"enabled"`
	ProjectID string `json:"project_id,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	Token     string `json:"token,omitempty"`
}

type controller struct {
	project string
	tokens  tokenIssuer
}

// InitModule starts the mirror when Firestore is configured. A missing or
// wrong configuration never stops the server: the app then works without
// live updates.
func InitModule(server *gin.Engine, db *gorm.DB, middleware middleware.Middleware) {
	c := controller{}
	project, store, authClient, err := connect(context.Background())
	switch {
	case errors.Is(err, errDisabled):
		log.Println("[REALTIME] off: FIRESTORE_PROJECT_ID not set")
	case err != nil:
		log.Printf("[REALTIME] off: %v", err)
	default:
		c = controller{project, authClient}
		go worker{db, store}.run(context.Background())
		log.Printf("[REALTIME] mirroring to project %s", project)
	}
	server.POST("/api/v1/realtime/session", middleware.Authenticate(), c.open)
}

// open signs the logged-in user in to Firestore, so the security rules can
// tell whose documents they may read.
func (c controller) open(ctx *gin.Context) {
	if c.tokens == nil {
		response.NewSuccess("realtime off", session{}).Send(ctx)
		return
	}
	userID := ctx.GetString("user_id")
	token, err := c.tokens.CustomToken(ctx.Request.Context(), userID)
	if err != nil {
		log.Printf("[REALTIME] session: %v", err)
		response.NewFailed("realtime session failed", myerror.New("Pembaruan langsung belum bisa dipakai.", myerror.SystemError)).Send(ctx)
		return
	}
	response.NewSuccess("realtime session", session{true, c.project, userID, token}).Send(ctx)
}
