package controller

import (
	"rextra-backend/internal/modules/career_plan/service"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// run answers with what fn returns for the signed-in user.
func run(ctx *gin.Context, what string, fn func(uid string) (any, error)) {
	uid, ok := userID(ctx)
	if !ok {
		return
	}
	data, err := fn(uid)
	if err != nil {
		response.NewFailed("failed "+what, err).Send(ctx)
		return
	}
	response.NewSuccess("success "+what, data).Send(ctx)
}

func withStep(ctx *gin.Context, what string, fn func(uid string, req service.StepRequest) (any, error)) {
	run(ctx, what, func(uid string) (any, error) {
		var req service.StepRequest
		if err := ctx.ShouldBindJSON(&req); err != nil {
			return nil, myerror.InvalidRequest(err)
		}
		return fn(uid, req)
	})
}

func (c *careerPlanController) Options(ctx *gin.Context) {
	run(ctx, "get career plan options", func(string) (any, error) { return c.service.Options(ctx) })
}

func (c *careerPlanController) Roadmap(ctx *gin.Context) {
	run(ctx, "get roadmap", func(uid string) (any, error) { return c.service.Roadmap(ctx, uid, ctx.Param("id")) })
}

func (c *careerPlanController) SuggestSteps(ctx *gin.Context) {
	run(ctx, "suggest steps", func(uid string) (any, error) {
		n, err := c.service.SuggestSteps(ctx, uid, ctx.Param("id"))
		return gin.H{"created": n}, err
	})
}

func (c *careerPlanController) AddStep(ctx *gin.Context) {
	withStep(ctx, "add step", func(uid string, req service.StepRequest) (any, error) {
		return c.service.AddStep(ctx, uid, ctx.Param("id"), req)
	})
}

func (c *careerPlanController) UpdateStep(ctx *gin.Context) {
	withStep(ctx, "update step", func(uid string, req service.StepRequest) (any, error) {
		return c.service.UpdateStep(ctx, uid, ctx.Param("id"), ctx.Param("step"), req)
	})
}

func (c *careerPlanController) DeleteStep(ctx *gin.Context) {
	run(ctx, "delete step", func(uid string) (any, error) {
		return nil, c.service.DeleteStep(ctx, uid, ctx.Param("id"), ctx.Param("step"))
	})
}
