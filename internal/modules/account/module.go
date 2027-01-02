package account

import (
	_ "embed"
	"errors"
	"log"
	"net/http"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	myerror "rextra-backend/internal/pkg/error"
	myfirebase "rextra-backend/internal/pkg/firebase"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// page is the public address Google Play asks for: how to delete an account,
// also for someone who no longer has the app.
//
//go:embed page.html
var page []byte

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware, payments settler) {
	s := Service{db: db, payments: payments}
	client, err := myfirebase.OptionalAuthClient()
	if err != nil {
		log.Fatalf("firebase: %v", err)
	}
	// A nil *auth.Client stored in the interface would not compare equal to nil.
	if client != nil {
		s.firebase = client
	}
	register(server, s, m)
}

func register(server *gin.Engine, s Service, m middleware.Middleware) {
	server.GET("/hapus-akun", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", page)
	})
	// For requests that reach support instead of the app.
	server.DELETE("/api/v1/admin/accounts", m.Authenticate(), m.OnlyAllow("ADMIN"), func(c *gin.Context) {
		var in struct {
			Email   string `json:"email" binding:"required"`
			Confirm string `json:"confirm"`
		}
		if err := c.ShouldBindJSON(&in); err != nil || in.Confirm != Confirmation {
			response.NewFailed("failed delete account", myerror.InvalidRequest(errors.New("email: required, confirm: must be "+Confirmation))).Send(c)
			return
		}
		var user entity.User
		err := s.db.WithContext(c.Request.Context()).Select("id").Where("email = ?", in.Email).Take(&user).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = myerror.RecordNotFound("akun")
		}
		if err == nil {
			err = s.Delete(c.Request.Context(), user.ID.String())
		}
		if err != nil {
			response.NewFailed("failed delete account", err).Send(c)
			return
		}
		log.Printf("[ACCOUNT] %s deleted by admin %s", user.ID, c.GetString("user_id"))
		response.NewSuccess("account deleted", nil).Send(c)
	})
	server.DELETE("/api/v1/auth/me", m.AuthenticateAnyAge(), func(c *gin.Context) {
		var in struct {
			Confirm string `json:"confirm"`
		}
		if err := c.ShouldBindJSON(&in); err != nil || in.Confirm != Confirmation {
			response.NewFailed("failed delete account", myerror.InvalidRequest(errors.New("confirm: must be "+Confirmation))).Send(c)
			return
		}
		if err := s.Delete(c.Request.Context(), c.GetString("user_id")); err != nil {
			response.NewFailed("failed delete account", err).Send(c)
			return
		}
		response.NewSuccess("account deleted", nil).Send(c)
	})
}
