package routes

import (
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/checkout/controller"

	"github.com/gin-gonic/gin"
)

func ServeCheckout(app *gin.Engine, ctrl controller.CheckoutController, mw middleware.Middleware) {
	// Signed, short-lived links: the browser that opens them has no login.
	app.GET("/api/v1/checkout/invoice/download", ctrl.InvoiceDownload)

	r := app.Group("/api/v1/checkout")
	r.Use(mw.Authenticate())
	{
		r.GET("/prepare", ctrl.Prepare)
		r.POST("/calculate", ctrl.Calculate)
		r.POST("/initiate", ctrl.Initiate)
		r.GET("/channels", ctrl.GetPaymentChannels)
		r.GET("/token-options", ctrl.TopupOptions)
		r.POST("/token-topup", ctrl.InitiateTopup)
		r.POST("/token-calculate", ctrl.CalculateTopup)
		r.GET("/promos", ctrl.ListPromos)
		r.GET("/transactions", ctrl.GetTransactions)
		r.GET("/transaction/:transactionId", ctrl.GetTransaction)
		r.POST("/repeat/:transactionId", ctrl.Repeat)
		r.POST("/cancel/:transactionId", ctrl.Cancel)
		r.GET("/transaction/:transactionId/invoice", ctrl.Invoice)
		r.POST("/transaction/:transactionId/invoice-link", ctrl.InvoiceLink)
		r.POST("/transaction/:transactionId/invoice-email", ctrl.EmailInvoice)
	}
}
