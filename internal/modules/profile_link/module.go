package profile_link

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/profile_link/controller"
	"rextra-backend/internal/modules/profile_link/routes"
	"rextra-backend/internal/modules/profile_link/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	routes.Serve(server, controller.New(service.New(db)), m)
}
