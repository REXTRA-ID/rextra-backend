package controller

import (
	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/modules/exploration/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type ExplorationController struct{ service service.ExplorationService }

func NewExploration(s service.ExplorationService) *ExplorationController {
	return &ExplorationController{service: s}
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

func (c *ExplorationController) Types(ctx *gin.Context) {
	send(ctx, "get activity types", c.service.Types(), nil)
}

func (c *ExplorationController) List(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.List(ctx, uid)
		send(ctx, "get activities", data, err)
	}
}

func (c *ExplorationController) Create(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.ExplorationActivityRequest](ctx); ok {
		data, err := c.service.Create(ctx, uid, req)
		send(ctx, "create activity", data, err)
	}
}

func (c *ExplorationController) Get(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.Get(ctx, uid, ctx.Param("id"))
		send(ctx, "get activity", data, err)
	}
}

func (c *ExplorationController) Update(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.ExplorationActivityRequest](ctx); ok {
		data, err := c.service.Update(ctx, uid, ctx.Param("id"), req)
		send(ctx, "update activity", data, err)
	}
}

func (c *ExplorationController) Delete(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		send(ctx, "delete activity", nil, c.service.Delete(ctx, uid, ctx.Param("id")))
	}
}

func (c *ExplorationController) SaveToPortfolio(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if req, ok := bind[dto_request.ExplorationToPortfolioRequest](ctx); ok {
		data, err := c.service.SaveToPortfolio(ctx, uid, ctx.Param("id"), req)
		send(ctx, "save activity to portfolio", data, err)
	}
}

func (c *ExplorationController) CatalogFilters(ctx *gin.Context) {
	data, err := c.service.CatalogFilters(ctx)
	send(ctx, "get catalog filters", data, err)
}

func (c *ExplorationController) Catalog(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	var q dto_request.ExplorationCatalogQuery
	if err := ctx.ShouldBindQuery(&q); err != nil {
		response.NewFailed("failed get query", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	data, err := c.service.Catalog(ctx, uid, q)
	send(ctx, "get catalog", data, err)
}

func (c *ExplorationController) CatalogItem(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.CatalogItem(ctx, uid, ctx.Param("id"))
		send(ctx, "get catalog item", data, err)
	}
}

func (c *ExplorationController) Recommendations(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.Recommendations(ctx, uid)
		send(ctx, "get recommendations", data, err)
	}
}
