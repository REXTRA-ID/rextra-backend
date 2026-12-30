package auth

import (
	"log"
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/auth/controller"
	auth "rextra-backend/internal/modules/auth/repository"
	"rextra-backend/internal/modules/auth/routes"
	"rextra-backend/internal/modules/auth/service"
	membership "rextra-backend/internal/modules/membership/repository"
	user "rextra-backend/internal/modules/user/repository"
	mailer "rextra-backend/internal/pkg/email"
	myfirebase "rextra-backend/internal/pkg/firebase"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func InitModule(server *gin.Engine, db *gorm.DB, middleware middleware.Middleware, mailerService mailer.Mailer) {
	// Repository
	userRepository := user.NewUserRepository(db)
	membershipRepository := membership.NewUserMembershipRepository(db)
	membershipPlanRepository := membership.NewMembershipPlanRepository(db)
	sessionRepository := auth.NewSession(db)

	firebaseClient, err := myfirebase.OptionalAuthClient()
	if err != nil {
		log.Fatalf("firebase: %v", err)
	}
	if firebaseClient == nil {
		log.Println("no FIREBASE_SERVICE_ACCOUNT_KEY or FIREBASE_PROJECT_ID: Google login is disabled")
	}

	// Service
	authService := service.NewAuth(
		userRepository,
		membershipRepository,
		membershipPlanRepository,
		sessionRepository,
		mailerService,
		firebaseClient,
		db,
	)

	// Controller
	authController := controller.NewAuth(authService)

	// Routes
	routes.ServeAuth(server, authController, middleware)
}
