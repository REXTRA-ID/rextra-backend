package controller

import (
	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/modules/career_plan/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
)

type (
	CareerPlanController interface {
		List(ctx *gin.Context)
		Create(ctx *gin.Context)
		Get(ctx *gin.Context)
		Update(ctx *gin.Context)
		Delete(ctx *gin.Context)
		Options(ctx *gin.Context)
		Roadmap(ctx *gin.Context)
		AddStep(ctx *gin.Context)
		SuggestSteps(ctx *gin.Context)
		UpdateStep(ctx *gin.Context)
		DeleteStep(ctx *gin.Context)
	}
	careerPlanController struct{ service service.CareerPlanService }
)

func NewCareerPlan(s service.CareerPlanService) CareerPlanController {
	return &careerPlanController{service: s}
}

func userID(ctx *gin.Context) (string, bool) {
	id, err := utils.GetUserIdFromCtx(ctx)
	if err != nil {
		response.NewFailed("failed get user id from context", myerror.InvalidRequest(err)).Send(ctx)
		return "", false
	}
	return id, true
}

func body(ctx *gin.Context) (dto_request.CareerPlanRequest, bool) {
	var req dto_request.CareerPlanRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed get data from body", myerror.InvalidRequest(err)).Send(ctx)
		return req, false
	}
	return req, true
}

func (c *careerPlanController) List(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	plans, err := c.service.List(ctx, uid)
	if err != nil {
		response.NewFailed("failed get career plans", err).Send(ctx)
		return
	}
	response.NewSuccess("success get career plans", plans).Send(ctx)
}

func (c *careerPlanController) Create(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	req, ok := body(ctx)
	if !ok {
		return
	}
	plan, err := c.service.Create(ctx, uid, req)
	if err != nil {
		response.NewFailed("failed create career plan", err).Send(ctx)
		return
	}
	response.NewSuccess("success create career plan", plan).Send(ctx)
}

func (c *careerPlanController) Get(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	plan, err := c.service.Get(ctx, uid, ctx.Param("id"))
	if err != nil {
		response.NewFailed("failed get career plan", err).Send(ctx)
		return
	}
	response.NewSuccess("success get career plan", plan).Send(ctx)
}

func (c *careerPlanController) Update(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	req, ok := body(ctx)
	if !ok {
		return
	}
	plan, err := c.service.Update(ctx, uid, ctx.Param("id"), req)
	if err != nil {
		response.NewFailed("failed update career plan", err).Send(ctx)
		return
	}
	response.NewSuccess("success update career plan", plan).Send(ctx)
}

func (c *careerPlanController) Delete(ctx *gin.Context) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	if err := c.service.Delete(ctx, uid, ctx.Param("id")); err != nil {
		response.NewFailed("failed delete career plan", err).Send(ctx)
		return
	}
	response.NewSuccess("success delete career plan", nil).Send(ctx)
}
