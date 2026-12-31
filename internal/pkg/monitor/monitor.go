// Package monitor reports server errors to Sentry when SENTRY_DSN is set.
// Reports hold the route pattern and the error, never the request itself:
// no bodies, addresses, tokens, or user names.
package monitor

import (
	"fmt"
	"log"
	"os"
	"regexp"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/gin-gonic/gin"
)

var private = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+|eyJ[\w-]+\.[\w-]+\.[\w-]*|\+?\d{9,}`)

// Start turns reporting on; without SENTRY_DSN everything here does nothing.
func Start() {
	dsn := os.Getenv("SENTRY_DSN")
	if dsn == "" {
		return
	}
	if err := sentry.Init(options(dsn)); err != nil {
		log.Printf("[MONITOR] off: %v", err)
	}
}

func options(dsn string) sentry.ClientOptions {
	return sentry.ClientOptions{
		Dsn:              dsn,
		Environment:      os.Getenv("APP_MODE"),
		Release:          os.Getenv("APP_VERSION"),
		AttachStacktrace: true,
		BeforeSend: func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			e.Request, e.User, e.ServerName = nil, sentry.User{}, ""
			e.Message = scrub(e.Message)
			for i := range e.Exception {
				e.Exception[i].Value = scrub(e.Exception[i].Value)
			}
			return e
		},
	}
}

func scrub(s string) string { return private.ReplaceAllString(s, "[disamarkan]") }

// Flush sends what is still waiting; call it before the process ends.
func Flush() { sentry.Flush(2 * time.Second) }

// Report sends an error from outside a request, such as a background job.
func Report(where string, err error) {
	sentry.WithScope(func(scope *sentry.Scope) {
		scope.SetTag("where", where)
		sentry.CaptureException(err)
	})
}

// Requests reports every answer of 500 and up. The cause comes from ctx.Errors.
func Requests() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Next()
		status := ctx.Writer.Status()
		if status < 500 {
			return
		}
		err := fmt.Errorf("answered %d", status)
		if last := ctx.Errors.Last(); last != nil {
			err = last.Err
		}
		Report(ctx.Request.Method+" "+ctx.FullPath(), err)
	}
}
