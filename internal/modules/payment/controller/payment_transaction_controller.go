package controller

import (
	"io"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/modules/payment/service"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type (
	PaymentTransactionController interface {
		GetMyTransactions(ctx *gin.Context)
		GetMyTransactionDetail(ctx *gin.Context)
		CalculatePrice(ctx *gin.Context)
		GetAllTransactions(ctx *gin.Context)
		GetTransactionDetail(ctx *gin.Context)
		CancelTransaction(ctx *gin.Context)
		HandleXenditWebhook(ctx *gin.Context)
		PaymentFinished(ctx *gin.Context)
		SimulatePayment(ctx *gin.Context)
	}

	paymentTransactionController struct {
		service service.PaymentTransactionService
	}
)

func NewPaymentTransactionController(svc service.PaymentTransactionService) PaymentTransactionController {
	return &paymentTransactionController{service: svc}
}

func (c *paymentTransactionController) GetMyTransactions(ctx *gin.Context) {
	userID, _ := utils.GetUserIdFromCtx(ctx)
	var req dto_request.MyTransactionFilterRequest
	ctx.ShouldBindQuery(&req)
	result, err := c.service.GetMyTransactions(ctx, userID, req)
	if err != nil { response.NewFailed("failed get", err).Send(ctx); return }
	response.NewSuccess("retrieved", result).Send(ctx)
}

func (c *paymentTransactionController) GetMyTransactionDetail(ctx *gin.Context) {
	userID, _ := utils.GetUserIdFromCtx(ctx)
	result, err := c.service.GetTransactionDetail(ctx, ctx.Param("transactionId"), userID)
	if err != nil { response.NewFailed("failed get", err).Send(ctx); return }
	response.NewSuccess("retrieved", result).Send(ctx)
}

func (c *paymentTransactionController) CalculatePrice(ctx *gin.Context) {
	userID, _ := utils.GetUserIdFromCtx(ctx)
	var req dto_request.CalculatePriceRequest
	ctx.ShouldBindJSON(&req)
	result, err := c.service.CalculatePrice(ctx, req, userID)
	if err != nil { response.NewFailed("failed calc", err).Send(ctx); return }
	response.NewSuccess("calculated", result).Send(ctx)
}

func (c *paymentTransactionController) GetAllTransactions(ctx *gin.Context) {
	var req dto_request.PaymentTransactionFilterRequest
	ctx.ShouldBindQuery(&req)
	result, err := c.service.GetAllTransactions(ctx, req)
	if err != nil { response.NewFailed("failed get all", err).Send(ctx); return }
	response.NewSuccess("retrieved", result).Send(ctx)
}

func (c *paymentTransactionController) GetTransactionDetail(ctx *gin.Context) {
	result, err := c.service.GetTransactionDetail(ctx, ctx.Param("transactionId"), "")
	if err != nil { response.NewFailed("failed get", err).Send(ctx); return }
	response.NewSuccess("retrieved", result).Send(ctx)
}

func (c *paymentTransactionController) CancelTransaction(ctx *gin.Context) {
	var req dto_request.CancelTransactionRequest
	ctx.ShouldBindJSON(&req)
	if err := c.service.CancelTransaction(ctx, ctx.Param("transactionId"), req); err != nil { response.NewFailed("failed cancel", err).Send(ctx); return }
	response.NewSuccess("cancelled", nil).Send(ctx)
}

// HandleXenditWebhook answers 2xx once the webhook is applied, so Xendit
// stops retrying; a bad token is refused.
func (c *paymentTransactionController) HandleXenditWebhook(ctx *gin.Context) {
	rawBody, err := io.ReadAll(io.LimitReader(ctx.Request.Body, 1<<20))
	if err != nil { response.NewFailed("bad body", err).Send(ctx); return }
	if err := c.service.HandleXenditWebhook(ctx, ctx.GetHeader("x-callback-token"), rawBody); err != nil {
		response.NewFailed("webhook rejected", err).Send(ctx)
		return
	}
	response.NewSuccess("webhook processed", nil).Send(ctx)
}

// PaymentFinished is where an e-wallet sends the user back after paying.
func (c *paymentTransactionController) PaymentFinished(ctx *gin.Context) {
	ctx.Header("Content-Type", "text/html; charset=utf-8")
	ctx.String(200, `<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>REXTRA</title></head>`+
		`<body style="font-family:sans-serif;text-align:center;padding:48px 24px;color:#1a2233"><h1 style="font-size:20px">Pembayaran diproses</h1>`+
		`<p>Kembali ke aplikasi REXTRA untuk melihat status pembayaranmu.</p></body></html>`)
}

func (c *paymentTransactionController) SimulatePayment(ctx *gin.Context) {
	if err := c.service.SimulatePayment(ctx, ctx.Param("transactionId")); err != nil {
		response.NewFailed("failed to simulate payment", err).Send(ctx)
		return
	}
	response.NewSuccess("simulated success", nil).Send(ctx)
}
