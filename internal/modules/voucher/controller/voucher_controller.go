package controller

import (
	"net/http"

	"rextra-backend/internal/modules/voucher/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type VoucherController interface {
	Redeem(ctx *gin.Context)
	Generate(ctx *gin.Context)
}

type voucherController struct {
	service service.VoucherService
}

func NewVoucherController(svc service.VoucherService) VoucherController {
	return &voucherController{service: svc}
}

type redeemRequest struct {
	Code string `json:"code" binding:"required"`
}

type generateRequest struct {
	Count       int    `json:"count" binding:"required"`
	TokenAmount int64  `json:"token_amount"`
	Prefix      string `json:"prefix"`
}

// fail sends err with its own message, so the app can show it as is.
func fail(ctx *gin.Context, err error) {
	response.NewFailed(err.Error(), err).Send(ctx)
}

func (c *voucherController) Redeem(ctx *gin.Context) {
	userID, err := utils.GetUserIdFromCtx(ctx)
	if err != nil {
		fail(ctx, myerror.UserNotLogin())
		return
	}
	var req redeemRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		fail(ctx, myerror.New("Kode akses wajib diisi", myerror.Error_InvalidRequest))
		return
	}
	added, balance, err := c.service.Redeem(ctx, userID, req.Code)
	if err != nil {
		fail(ctx, err)
		return
	}
	response.NewSuccess("Kode akses berhasil dipakai", gin.H{
		"code":         service.NormalizeVoucherCode(req.Code),
		"tokens_added": added,
		"balance":      balance,
	}).Send(ctx)
}

func (c *voucherController) Generate(ctx *gin.Context) {
	adminID, err := utils.GetUserIdFromCtx(ctx)
	if err != nil {
		fail(ctx, myerror.UserNotLogin())
		return
	}
	var req generateRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		fail(ctx, myerror.InvalidRequest(err))
		return
	}
	codes, err := c.service.Generate(ctx, adminID, req.Count, req.TokenAmount, req.Prefix)
	if err != nil {
		fail(ctx, err)
		return
	}
	amount := req.TokenAmount
	if amount == 0 {
		amount = service.DefaultVoucherTokenAmount
	}
	response.NewSuccess("Kode akses dibuat", gin.H{
		"count":        len(codes),
		"token_amount": amount,
		"codes":        codes,
	}).ChangeStatusCode(http.StatusCreated).Send(ctx)
}
