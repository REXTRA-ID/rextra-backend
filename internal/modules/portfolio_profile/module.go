package portfolio_profile

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/access"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	s, gate := NewService(db), access.New(db)
	server.GET("/api/v1/p/:code", s.servePage)

	r := server.Group("/api/v1/portfolio", m.Authenticate())
	r.GET("/skills", handle("get portfolio skills", func(c *gin.Context, uid uuid.UUID) (any, error) { return s.Skills(c, uid) }))
	r.GET("/skills/options", handle("get skill options", func(c *gin.Context, _ uuid.UUID) (any, error) { return s.SkillOptions(c) }))
	r.POST("/skills/detect", handle("detect skills", func(c *gin.Context, _ uuid.UUID) (any, error) {
		var in struct {
			Text string `json:"text" binding:"max=4000"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			return nil, myerror.InvalidRequest(err)
		}
		return s.Detect(c, in.Text)
	}))
	r.GET("/public", handle("get public profile", func(c *gin.Context, uid uuid.UUID) (any, error) { return s.Public(c, uid) }))
	r.PUT("/public", handle("save public profile", func(c *gin.Context, uid uuid.UUID) (any, error) {
		var in Settings
		if err := c.ShouldBindJSON(&in); err != nil {
			return nil, myerror.InvalidRequest(err)
		}
		// Only publishing needs a plan; editing a shared page and stopping do not.
		if in.Enabled {
			now, err := s.Public(c, uid)
			if err != nil {
				return nil, err
			}
			if !now.Enabled {
				if err := gate.Require(c, uid, access.PublicProfile); err != nil {
					return nil, err
				}
			}
		}
		return s.SavePublic(c, uid, in)
	}))
	r.POST("/public/new-link", handle("replace public link", func(c *gin.Context, uid uuid.UUID) (any, error) { return s.NewLink(c, uid) }))
}

func handle(what string, fn func(*gin.Context, uuid.UUID) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := utils.GetUserIdFromCtx(c)
		if err != nil {
			response.NewFailed("failed get user id from context", myerror.InvalidRequest(err)).Send(c)
			return
		}
		uid, err := uuid.Parse(id)
		if err != nil {
			response.NewFailed("failed get user id from context", myerror.InvalidRequest(err)).Send(c)
			return
		}
		data, err := fn(c, uid)
		if err != nil {
			response.NewFailed("failed "+what, err).Send(c)
			return
		}
		response.NewSuccess("success "+what, data).Send(c)
	}
}
