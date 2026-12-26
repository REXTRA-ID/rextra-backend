package voucher

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/voucher/controller"
	"rextra-backend/internal/modules/voucher/repository"
	"rextra-backend/internal/modules/voucher/routes"
	"rextra-backend/internal/modules/voucher/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, mw middleware.Middleware) {
	svc := service.NewVoucherService(repository.NewVoucherRepository(db), db)
	routes.ServeVoucher(server, controller.NewVoucherController(svc), mw)
}
