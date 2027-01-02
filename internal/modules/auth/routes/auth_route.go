package routes

import (
	"rextra-backend/internal/modules/auth/controller"
	"rextra-backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

// The parameter below hides the package of the same name.
var limitAuth = middleware.LimitAuth

func ServeAuth(app *gin.Engine, authcontroller controller.AuthController, middleware middleware.Middleware) {
	routes := app.Group("/api/v1/auth", limitAuth())
	{
		routes.POST("/login", authcontroller.Login)
		routes.POST("/register", authcontroller.Register)
		routes.GET("/verify", authcontroller.Verify)
		routes.POST("/send-email", authcontroller.SendVerificationEmail)
		routes.POST("/forget", authcontroller.ForgetPassword)
		routes.GET("/reset", authcontroller.ResetPage)
		routes.POST("/change", authcontroller.ChangePassword)
		routes.GET("/me", middleware.AuthenticateAnyAge(), authcontroller.Me)
		routes.PUT("/me/study", middleware.Authenticate(), authcontroller.UpdateStudy)
		routes.PUT("/me/birth-date", middleware.AuthenticateAnyAge(), authcontroller.SetBirthDate)
		routes.PUT("/me/ai-consent", middleware.Authenticate(), authcontroller.SetAIConsent)
		routes.DELETE("/logout", middleware.AuthenticateAnyAge(), authcontroller.Logout)

		routes.POST("/google", authcontroller.LoginWithGoogle)
	}
}
