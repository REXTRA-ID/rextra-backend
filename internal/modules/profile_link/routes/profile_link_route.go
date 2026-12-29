package routes

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/profile_link/controller"

	"github.com/gin-gonic/gin"
)

func Serve(app *gin.Engine, c *controller.ProfileLinkController, m middleware.Middleware) {
	r := app.Group("/api/v1/profile/links", m.Authenticate())
	{
		r.GET("", c.List)
		r.PUT("", c.Replace)
	}
}
