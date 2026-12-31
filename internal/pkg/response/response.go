package response

import (
	"errors"
	"net/http"
	"os"
	myerror "rextra-backend/internal/pkg/error"
	mylog "rextra-backend/internal/pkg/logger"

	"github.com/gin-gonic/gin"
)

type Response struct {
	StatusCode int    `json:"-"`
	Success    bool   `json:"success"`
	Message    string `json:"message"`
	Error      any    `json:"error,omitempty"`
	ErrorCode  any    `json:"error_code,omitempty"`
	Data       any    `json:"data,omitempty"`
	Meta       any    `json:"meta,omitempty"`

	cause error
}

func NewSuccess(msg string, data any, meta ...any) Response {
	res := Response{
		StatusCode: http.StatusOK,
		Success:    true,
		Message:    msg,
		Data:       data,
	}

	if len(meta) > 0 {
		res.Meta = meta[0]
	}

	return res
}

// response default status code internal server error (500)
func NewFailed(msg string, err error, data ...any) Response {
	res := Response{
		StatusCode: http.StatusInternalServerError,
		Success:    false,
		Message:    msg,
		Error:      err.Error(),
		cause:      err,
	}

	if myErr, ok := err.(myerror.Error); ok {
		appMode := os.Getenv("APP_MODE")
		res.StatusCode = myErr.StatusCode
		res.ErrorCode = myErr.ErrorCode
		if appMode == "development" && myErr.Detail != "" {
			res.Error = myErr.Detail
		} else {
			mylog.Errorf(myErr.Details())
		}
	} else if os.Getenv("APP_MODE") != "development" {
		// Nobody wrote this text for users; it can hold a query or a stack detail.
		mylog.Errorf("%s: %v", msg, err)
		res.Error = "Terjadi kesalahan di server. Coba lagi sebentar."
		res.ErrorCode = myerror.SystemError
	}

	if len(data) > 0 {
		res.Data = data
	}

	return res
}

func (r Response) ChangeStatusCode(statusCode int) Response {
	res := r
	res.StatusCode = statusCode
	return res
}

func (r Response) Send(ctx *gin.Context) {
	sendStatus := r.StatusCode
	r.record(ctx)
	ctx.JSON(sendStatus, r)
}

// SendPage answers a browser with a page instead of JSON.
func (r Response) SendPage(ctx *gin.Context, html []byte) {
	r.record(ctx)
	ctx.Data(r.StatusCode, "text/html; charset=utf-8", html)
}

func (r Response) SendWithAbort(ctx *gin.Context) {
	sendStatus := r.StatusCode
	r.record(ctx)
	ctx.AbortWithStatusJSON(sendStatus, r)
}

// record keeps the cause of a server error for the monitor.
func (r Response) record(ctx *gin.Context) {
	if r.StatusCode < http.StatusInternalServerError || r.cause == nil {
		return
	}
	cause := r.cause
	if e, ok := cause.(myerror.Error); ok {
		cause = errors.New(e.Details())
	}
	_ = ctx.Error(cause)
}
