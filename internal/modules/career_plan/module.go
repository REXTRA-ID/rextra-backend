package career_plan

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/access"
	"rextra-backend/internal/modules/career_plan/controller"
	"rextra-backend/internal/modules/career_plan/routes"
	"rextra-backend/internal/modules/career_plan/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	routes.ServeCareerPlan(server, controller.NewCareerPlan(service.NewCareerPlan(db)), m, access.Guard(db))
}
