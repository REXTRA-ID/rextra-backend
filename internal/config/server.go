package config

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// newEngine is gin.Default with two differences: links with a token in the
// query are not written to the log, and the client address comes from
// X-Forwarded-For only when a proxy on a private network sent it.
func newEngine() *gin.Engine {
	app := gin.New()
	app.Use(gin.LoggerWithFormatter(accessLine), gin.Recovery())
	if err := app.SetTrustedProxies([]string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"}); err != nil {
		panic(err)
	}
	return app
}

func accessLine(p gin.LogFormatterParams) string {
	path, _, _ := strings.Cut(p.Path, "?")
	return fmt.Sprintf("[GIN] %s | %d | %v | %s | %s %s\n", p.TimeStamp.Format("2006/01/02 15:04:05"), p.StatusCode, p.Latency, p.ClientIP, p.Method, path)
}

// ready answers 200 only while the database answers too; /api/ping does not
// look at it.
func ready(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if err := db.WithContext(ctx).Exec("SELECT 1").Error; err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"message": "database"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "siap"})
	}
}
