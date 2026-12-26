package routes

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/voucher/controller"

	"github.com/gin-gonic/gin"
)

func ServeVoucher(app *gin.Engine, ctrl controller.VoucherController, mw middleware.Middleware) {
	user := app.Group("/api/v1/vouchers", mw.Authenticate(), mw.OnlyAllow("USER"))
	user.POST("/redeem", ctrl.Redeem)

	admin := app.Group("/api/v1/admin/vouchers", mw.Authenticate(), mw.OnlyAllow("ADMIN"))
	admin.POST("/generate", ctrl.Generate)
}
