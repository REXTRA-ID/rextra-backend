package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const maxAuthBody = 64 << 10

// limiter counts per key in memory, which is right for a single server.
type limiter struct {
	mu    sync.Mutex
	seen  map[string]*visitor
	every time.Duration
	burst int
}

type visitor struct {
	*rate.Limiter
	last time.Time
}

func newLimiter(every time.Duration, burst int) *limiter {
	return &limiter{seen: map[string]*visitor{}, every: every, burst: burst}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.seen) > 10_000 {
		// A key idle this long has its full allowance back.
		for k, v := range l.seen {
			if now.Sub(v.last) > l.every*time.Duration(l.burst) {
				delete(l.seen, k)
			}
		}
	}
	v := l.seen[key]
	if v == nil {
		v = &visitor{Limiter: rate.NewLimiter(rate.Every(l.every), l.burst)}
		l.seen[key] = v
	}
	v.last = now
	return v.AllowN(now, 1)
}

// LimitAuth slows down password guessing and email flooding on /auth.
// The limit per address is loose: a whole campus can share one address.
func LimitAuth() gin.HandlerFunc {
	perAddress := newLimiter(time.Second, 60)
	perLogin := newLimiter(6*time.Second, 10)
	perMailbox := newLimiter(time.Minute, 3)

	return func(ctx *gin.Context) {
		if ctx.Request.Method != http.MethodPost {
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxAuthBody))
		if err != nil {
			response.NewFailed("request too large", myerror.InvalidRequest(err)).SendWithAbort(ctx)
			return
		}
		ctx.Request.Body = io.NopCloser(bytes.NewReader(body))
		var in struct {
			Email string `json:"email"`
		}
		_ = json.Unmarshal(body, &in)
		email := strings.ToLower(strings.TrimSpace(in.Email))

		ok := perAddress.allow(ctx.ClientIP())
		switch path := ctx.FullPath(); {
		case email == "":
		case strings.HasSuffix(path, "/login"):
			ok = ok && perLogin.allow(ctx.ClientIP()+" "+email)
		case strings.HasSuffix(path, "/forget"), strings.HasSuffix(path, "/send-email"):
			ok = ok && perMailbox.allow(path+" "+email)
		}
		if !ok {
			ctx.Header("Retry-After", "60")
			response.NewFailed("too many requests", myerror.New("Terlalu banyak percobaan. Coba lagi dalam 1 menit.", myerror.Error_APILocked)).
				ChangeStatusCode(http.StatusTooManyRequests).SendWithAbort(ctx)
		}
	}
}
