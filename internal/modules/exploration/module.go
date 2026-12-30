package exploration

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/access"
	"rextra-backend/internal/modules/exploration/controller"
	"rextra-backend/internal/modules/exploration/routes"
	"rextra-backend/internal/modules/exploration/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	routes.ServeExploration(server, controller.NewExploration(service.New(db)), m, access.Guard(db))
}
