package jejak_studi

import (
	"rextra-backend/internal/middleware"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	s := NewService(db)
	r := server.Group("/api/v1/jejak-studi", m.Authenticate())
	r.GET("", handle("get education", func(c *gin.Context, uid string) (any, error) { return s.List(c, uid) }))
	r.POST("", withRecord("create education", func(c *gin.Context, uid string, in Record) (any, error) { return s.Create(c, uid, in) }))
	r.POST("/import", handle("import education", func(c *gin.Context, uid string) (any, error) {
		var in struct {
			Records []Record `json:"records"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			return nil, myerror.InvalidRequest(err)
		}
		return s.Import(c, uid, in.Records)
	}))
	r.PUT("/:id", withRecord("update education", func(c *gin.Context, uid string, in Record) (any, error) {
		return s.Update(c, uid, c.Param("id"), in)
	}))
	r.POST("/:id/complete", withRecord("complete education", func(c *gin.Context, uid string, in Record) (any, error) {
		return s.Complete(c, uid, c.Param("id"), in)
	}))
	r.POST("/:id/start", withRecord("start education", func(c *gin.Context, uid string, in Record) (any, error) {
		return s.Start(c, uid, c.Param("id"), in)
	}))
	r.DELETE("/:id", handle("delete education", func(c *gin.Context, uid string) (any, error) {
		return nil, s.Delete(c, uid, c.Param("id"))
	}))
}

func handle(what string, fn func(*gin.Context, string) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid, err := utils.GetUserIdFromCtx(c)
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

func withRecord(what string, fn func(*gin.Context, string, Record) (any, error)) gin.HandlerFunc {
	return handle(what, func(c *gin.Context, uid string) (any, error) {
		var in Record
		if err := c.ShouldBindJSON(&in); err != nil {
			return nil, myerror.InvalidRequest(err)
		}
		return fn(c, uid, in)
	})
}
