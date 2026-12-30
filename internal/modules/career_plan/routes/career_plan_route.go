package routes

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/career_plan/controller"

	"github.com/gin-gonic/gin"
)

func ServeCareerPlan(app *gin.Engine, c controller.CareerPlanController, m middleware.Middleware, guard gin.HandlerFunc) {
	r := app.Group("/api/v1/career-plans", m.Authenticate(), guard)
	{
		r.GET("", c.List)
		r.POST("", c.Create)
		r.GET("/options", c.Options)
		r.GET("/:id", c.Get)
		r.PUT("/:id", c.Update)
		r.DELETE("/:id", c.Delete)
		r.GET("/:id/roadmap", c.Roadmap)
		r.POST("/:id/steps", c.AddStep)
		r.POST("/:id/steps/suggest", c.SuggestSteps)
		r.PUT("/:id/steps/:step", c.UpdateStep)
		r.DELETE("/:id/steps/:step", c.DeleteStep)
	}
}
