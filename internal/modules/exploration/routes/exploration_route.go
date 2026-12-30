package routes

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/exploration/controller"

	"github.com/gin-gonic/gin"
)

func ServeExploration(app *gin.Engine, c *controller.ExplorationController, m middleware.Middleware, guard gin.HandlerFunc) {
	r := app.Group("/api/v1/exploration", m.Authenticate(), guard)
	{
		r.GET("/types", c.Types)
		r.GET("/activities", c.List)
		r.POST("/activities", c.Create)
		r.GET("/activities/:id", c.Get)
		r.PUT("/activities/:id", c.Update)
		r.DELETE("/activities/:id", c.Delete)
		r.POST("/activities/:id/portfolio", c.SaveToPortfolio)
		r.GET("/catalog/filters", c.CatalogFilters)
		r.GET("/catalog", c.Catalog)
		r.GET("/recommendations", c.Recommendations)
		r.GET("/catalog/:id", c.CatalogItem)
	}
}
