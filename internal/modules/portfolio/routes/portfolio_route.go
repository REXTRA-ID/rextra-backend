package routes

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/portfolio/controller"

	"github.com/gin-gonic/gin"
)

func ServePortfolio(app *gin.Engine, c *controller.PortfolioController, m middleware.Middleware) {
	r := app.Group("/api/v1/portfolio", m.Authenticate())
	{
		r.GET("/categories", c.Categories)
		r.GET("/semesters", c.ListSemesters)
		r.POST("/semesters", c.CreateSemester)
		r.GET("/semesters/:id", c.GetSemester)
		r.PUT("/semesters/:id", c.UpdateSemester)
		r.DELETE("/semesters/:id", c.DeleteSemester)
		r.POST("/semesters/:id/activities", c.CreateActivity)
		r.GET("/activities/:id", c.GetActivity)
		r.PUT("/activities/:id", c.UpdateActivity)
		r.DELETE("/activities/:id", c.DeleteActivity)
	}
}
