package controller

import (
	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/modules/profile_link/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type ProfileLinkController struct{ service service.ProfileLinkService }

func New(s service.ProfileLinkService) *ProfileLinkController {
	return &ProfileLinkController{service: s}
}

func userID(ctx *gin.Context) (string, bool) {
	id, err := utils.GetUserIdFromCtx(ctx)
	if err != nil {
		response.NewFailed("failed get user id from context", myerror.InvalidRequest(err)).Send(ctx)
		return "", false
	}
	return id, true
}

func send(ctx *gin.Context, what string, data any, err error) {
	if err != nil {
		response.NewFailed("failed "+what, err).Send(ctx)
		return
	}
	response.NewSuccess("success "+what, data).Send(ctx)
}

func (c *ProfileLinkController) List(ctx *gin.Context) {
	if uid, ok := userID(ctx); ok {
		data, err := c.service.List(ctx, uid)
		send(ctx, "get profile links", data, err)
	}
}

func (c *ProfileLinkController) Replace(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	var req dto_request.ProfileLinksRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	data, err := c.service.Replace(ctx, uid, req)
	send(ctx, "save profile links", data, err)
}
