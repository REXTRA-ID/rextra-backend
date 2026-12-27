package careerprofile

import "github.com/gin-gonic/gin"

const aiPrefix = "/api/v1"

func static(path string) func(*gin.Context) string {
	return func(*gin.Context) string { return aiPrefix + path }
}

func withToken(path string) func(*gin.Context) string {
	return func(ctx *gin.Context) string { return aiPrefix + path + "/" + ctx.Param("token") }
}

// Register mounts the explicit allowlist of Kenali Diri routes; anything else
// under these prefixes is a 404 and never reaches the AI service. auth runs
// first on every route (Authenticate + OnlyAllow("USER") in production).
func Register(app *gin.Engine, c *Controller, auth ...gin.HandlerFunc) {
	v1 := app.Group("/api/v1", auth...)

	cp := v1.Group("/career-profile")
	cp.POST("/recommendation/start", c.Start(aiPrefix+"/career-profile/recommendation/start"))
	cp.POST("/fit-check/start", c.Start(aiPrefix+"/career-profile/fit-check/start"))
	cp.GET("/session/:token", c.Forward(withToken("/career-profile/session")))
	cp.POST("/session/:token/cancel", c.Forward(func(ctx *gin.Context) string {
		return aiPrefix + "/career-profile/session/" + ctx.Param("token") + "/cancel"
	}))
	cp.GET("/riasec/questions", c.Forward(static("/career-profile/riasec/questions")))
	cp.POST("/riasec/submit", c.Forward(static("/career-profile/riasec/submit")))
	cp.GET("/riasec/result/:token", c.Forward(withToken("/career-profile/riasec/result")))
	cp.GET("/result/personality/:token", c.Forward(withToken("/career-profile/result/personality")))
	cp.GET("/result/fit-check/:token", c.Forward(withToken("/career-profile/result/fit-check")))
	cp.GET("/result/recommendation/:token", c.Forward(withToken("/career-profile/result/recommendation")))
	cp.POST("/ikigai/start", c.Forward(static("/career-profile/ikigai/start")))
	cp.GET("/ikigai/dimensions", c.Forward(static("/career-profile/ikigai/dimensions")))
	cp.GET("/ikigai/content/:token", c.Forward(withToken("/career-profile/ikigai/content")))
	cp.POST("/ikigai/submit-dimension", c.Forward(static("/career-profile/ikigai/submit-dimension")))

	v1.GET("/kenali-diri/history", c.Forward(static("/history/")))
}
