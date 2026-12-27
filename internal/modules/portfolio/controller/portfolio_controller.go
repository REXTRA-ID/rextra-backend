package controller

import (
	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/modules/portfolio/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type PortfolioController struct{ service service.PortfolioService }

func NewPortfolio(s service.PortfolioService) *PortfolioController {
	return &PortfolioController{service: s}
}

func userID(ctx *gin.Context) (string, bool) {
	id, err := utils.GetUserIdFromCtx(ctx)
	if err != nil {
		response.NewFailed("failed get user id from context", myerror.InvalidRequest(err)).Send(ctx)
		return "", false
	}
	return id, true
}

func bind[T any](ctx *gin.Context) (T, bool) {
	var req T
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return req, false
	}
	return req, true
}

func send(ctx *gin.Context, what string, data any, err error) {
	if err != nil {
		response.NewFailed("failed "+what, err).Send(ctx)
		return
	}
	response.NewSuccess("success "+what, data).Send(ctx)
}

func (c *PortfolioController) Categories(ctx *gin.Context) {
	send(ctx, "get activity categories", service.ActivityCategories, nil)
}

func (c *PortfolioController) ListSemesters(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.ListSemesters(ctx, uid)
		send(ctx, "get portfolio semesters", data, err)
	}
}

func (c *PortfolioController) CreateSemester(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.PortfolioSemesterRequest](ctx); ok {
		data, err := c.service.CreateSemester(ctx, uid, req)
		send(ctx, "create portfolio semester", data, err)
	}
}

func (c *PortfolioController) GetSemester(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.GetSemester(ctx, uid, ctx.Param("id"))
		send(ctx, "get portfolio semester", data, err)
	}
}

func (c *PortfolioController) UpdateSemester(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.PortfolioSemesterRequest](ctx); ok {
		data, err := c.service.UpdateSemester(ctx, uid, ctx.Param("id"), req)
		send(ctx, "update portfolio semester", data, err)
	}
}

func (c *PortfolioController) DeleteSemester(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		send(ctx, "delete portfolio semester", nil, c.service.DeleteSemester(ctx, uid, ctx.Param("id")))
	}
}

func (c *PortfolioController) CreateActivity(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.PortfolioActivityRequest](ctx); ok {
		data, err := c.service.CreateActivity(ctx, uid, ctx.Param("id"), req)
		send(ctx, "create portfolio activity", data, err)
	}
}

func (c *PortfolioController) GetActivity(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.GetActivity(ctx, uid, ctx.Param("id"))
		send(ctx, "get portfolio activity", data, err)
	}
}

func (c *PortfolioController) UpdateActivity(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.PortfolioActivityRequest](ctx); ok {
		data, err := c.service.UpdateActivity(ctx, uid, ctx.Param("id"), req)
		send(ctx, "update portfolio activity", data, err)
	}
}

func (c *PortfolioController) DeleteActivity(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		send(ctx, "delete portfolio activity", nil, c.service.DeleteActivity(ctx, uid, ctx.Param("id")))
	}
}
