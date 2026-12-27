package portfolio

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/portfolio/controller"
	"rextra-backend/internal/modules/portfolio/routes"
	"rextra-backend/internal/modules/portfolio/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	routes.ServePortfolio(server, controller.NewPortfolio(service.NewPortfolio(db)), m)
}
