package controller

import (
	"errors"
	"net/http"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/modules/checkout/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type (
	CheckoutController interface {
		Prepare(ctx *gin.Context)
		Calculate(ctx *gin.Context)
		Initiate(ctx *gin.Context)
		Repeat(ctx *gin.Context)
		Cancel(ctx *gin.Context)
		GetTransaction(ctx *gin.Context)
		GetTransactions(ctx *gin.Context)
		GetPaymentChannels(ctx *gin.Context)
		TopupOptions(ctx *gin.Context)
		InitiateTopup(ctx *gin.Context)
		CalculateTopup(ctx *gin.Context)
		ListPromos(ctx *gin.Context)
		Invoice(ctx *gin.Context)
		InvoiceLink(ctx *gin.Context)
		InvoiceDownload(ctx *gin.Context)
		EmailInvoice(ctx *gin.Context)
	}

	checkoutController struct {
		svc service.CheckoutService
	}
)

func NewCheckoutController(svc service.CheckoutService) CheckoutController {
	return &checkoutController{svc: svc}
}

func (c *checkoutController) Prepare(ctx *gin.Context) {
	var req dto_request.CheckoutPrepareRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		response.NewFailed("failed get data from query", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.Prepare(ctx, userID, req)
	if err != nil {
		response.NewFailed("failed to prepare checkout", err).Send(ctx)
		return
	}
	response.NewSuccess("checkout data retrieved", result).Send(ctx)
}

func (c *checkoutController) Calculate(ctx *gin.Context) {
	var req dto_request.CheckoutCalculateRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.Calculate(ctx, userID, req)
	if err != nil {
		response.NewFailed("failed to calculate price", err).Send(ctx)
		return
	}
	response.NewSuccess("price calculated", result).Send(ctx)
}

func (c *checkoutController) Initiate(ctx *gin.Context) {
	var req dto_request.CheckoutInitiateRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.Initiate(ctx, userID, req)
	if err != nil {
		sendInitiateError(ctx, err)
		return
	}
	response.NewSuccess("transaction initiated successfully", result).Send(ctx)
}

// sendInitiateError answers 409 with the unpaid transaction to open, or the
// error itself.
func sendInitiateError(ctx *gin.Context, err error) {
	var pendingErr *service.ErrPendingTransactionExists
	if errors.As(err, &pendingErr) {
		ctx.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "kamu masih punya transaksi yang belum dibayar, selesaikan atau batalkan dulu",
			"data": gin.H{
				"existing_pending_trx_id": pendingErr.TransactionID,
			},
		})
		return
	}
	response.NewFailed("failed to initiate transaction", err).Send(ctx)
}

func (c *checkoutController) TopupOptions(ctx *gin.Context) {
	result, err := c.svc.TopupOptions(ctx)
	if err != nil {
		response.NewFailed("failed to retrieve token options", err).Send(ctx)
		return
	}
	response.NewSuccess("token options retrieved", result).Send(ctx)
}

func (c *checkoutController) InitiateTopup(ctx *gin.Context) {
	var req dto_request.TokenTopupRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.InitiateTopup(ctx, userID, req)
	if err != nil {
		sendInitiateError(ctx, err)
		return
	}
	response.NewSuccess("token top-up initiated", result).Send(ctx)
}

func (c *checkoutController) Repeat(ctx *gin.Context) {
	transactionID := ctx.Param("transactionId")
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.Repeat(ctx, userID, transactionID)
	if err != nil {
		response.NewFailed("failed to prepare repeat transaction", err).Send(ctx)
		return
	}
	response.NewSuccess("repeat data retrieved", result).Send(ctx)
}

func (c *checkoutController) Cancel(ctx *gin.Context) {
	transactionID := ctx.Param("transactionId")
	var req dto_request.CheckoutCancelRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	if err := c.svc.Cancel(ctx, userID, transactionID, req); err != nil {
		response.NewFailed("failed to cancel transaction", err).Send(ctx)
		return
	}
	response.NewSuccess("transaction cancelled successfully", nil).Send(ctx)
}

func (c *checkoutController) GetTransaction(ctx *gin.Context) {
	transactionID := ctx.Param("transactionId")
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.GetTransaction(ctx, userID, transactionID)
	if err != nil {
		response.NewFailed("failed to retrieve transaction", err).Send(ctx)
		return
	}
	response.NewSuccess("transaction retrieved", result).Send(ctx)
}

func sendPDF(ctx *gin.Context, pdf []byte, name string) {
	ctx.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	ctx.Header("Cache-Control", "no-store")
	ctx.Data(http.StatusOK, "application/pdf", pdf)
}

// Invoice: the PDF of a paid transaction, for the logged-in owner.
func (c *checkoutController) Invoice(ctx *gin.Context) {
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	pdf, name, err := c.svc.Invoice(ctx, userID, ctx.Param("transactionId"))
	if err != nil {
		response.NewFailed("failed to build invoice", err).Send(ctx)
		return
	}
	sendPDF(ctx, pdf, name)
}

// InvoiceLink: a short-lived download link the browser can open.
func (c *checkoutController) InvoiceLink(ctx *gin.Context) {
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	res, err := c.svc.InvoiceLink(ctx, userID, ctx.Param("transactionId"))
	if err != nil {
		response.NewFailed("failed to create invoice link", err).Send(ctx)
		return
	}
	response.NewSuccess("invoice link created", res).Send(ctx)
}

// InvoiceDownload serves a signed link; it needs no login.
func (c *checkoutController) InvoiceDownload(ctx *gin.Context) {
	pdf, name, err := c.svc.InvoiceByToken(ctx, ctx.Query("token"))
	if err != nil {
		response.NewFailed("invalid invoice link", err).Send(ctx)
		return
	}
	sendPDF(ctx, pdf, name)
}

// EmailInvoice sends the invoice to the account's email.
func (c *checkoutController) EmailInvoice(ctx *gin.Context) {
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	email, err := c.svc.EmailInvoice(ctx, userID, ctx.Param("transactionId"))
	if err != nil {
		response.NewFailed("failed to send invoice", err).Send(ctx)
		return
	}
	response.NewSuccess("invoice sent", dto_response.InvoiceEmailResponse{Email: email}).Send(ctx)
}

func (c *checkoutController) GetTransactions(ctx *gin.Context) {
	var req dto_request.MyTransactionFilterRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		response.NewFailed("failed get data from query", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	results, total, err := c.svc.GetTransactions(ctx, userID, req)
	if err != nil {
		response.NewFailed("failed to retrieve transactions", err).Send(ctx)
		return
	}
	response.NewSuccess("transactions retrieved", results, gin.H{
		"total":     total,
		"page":      req.Page,
		"page_size": req.PageSize,
	}).Send(ctx)
}

func (c *checkoutController) GetPaymentChannels(ctx *gin.Context) {
	result, err := c.svc.GetPaymentChannels(ctx)
	if err != nil {
		response.NewFailed("failed to retrieve payment channels", err).Send(ctx)
		return
	}
	response.NewSuccess("payment channels retrieved", result).Send(ctx)
}

func (c *checkoutController) CalculateTopup(ctx *gin.Context) {
	var req dto_request.TokenTopupCalculateRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.CalculateTopup(ctx, userID, req)
	if err != nil {
		response.NewFailed("failed to calculate token top-up", err).Send(ctx)
		return
	}
	response.NewSuccess("token top-up calculated", result).Send(ctx)
}

func (c *checkoutController) ListPromos(ctx *gin.Context) {
	var req dto_request.PromoListRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		response.NewFailed("failed get data from query", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	userIDStr, _ := utils.GetUserIdFromCtx(ctx)
	userID, _ := uuid.Parse(userIDStr)
	result, err := c.svc.ListPromos(ctx, userID, req)
	if err != nil {
		response.NewFailed("failed to retrieve promos", err).Send(ctx)
		return
	}
	response.NewSuccess("promos retrieved", result).Send(ctx)
}
