package cv

import (
	"context"
	"os"

	"rextra-backend/internal/middleware"
	"rextra-backend/internal/modules/access"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// InitModule needs AI_BACKEND_URL and CV_INTERNAL_KEY (same value as in
// REXTRA-AI) to create drafts; without them creating answers 503 and the
// other routes still work. PHOTO_BUCKET keeps photos in Cloud Storage.
func InitModule(server *gin.Engine, db *gorm.DB, mw middleware.Middleware) {
	var ai Drafter
	if base, key := os.Getenv("AI_BACKEND_URL"), os.Getenv("CV_INTERNAL_KEY"); base != "" && key != "" {
		ai = NewHTTPDrafter(base, key)
	}
	svc := NewService(db, ai)
	svc.startPhotoStorage(context.Background())
	Register(server, NewController(svc), mw.Authenticate(), mw.OnlyAllow("USER"), access.Guard(db))
}

// Register mounts the routes. The download route is public: its signed token
// is the credential.
func Register(app *gin.Engine, c *Controller, auth ...gin.HandlerFunc) {
	app.GET("/api/v1/cv-documents/pdf", c.Download)
	r := app.Group("/api/v1/cv-documents", auth...)
	r.GET("", c.List)
	r.POST("", c.Create)
	r.GET("/:id", c.Get)
	r.PUT("/:id", c.Update)
	r.DELETE("/:id", c.Delete)
	r.POST("/:id/pdf-link", c.PDFLink)
	r.GET("/:id/score", c.quality((*Service).Quality))
	r.POST("/:id/score", c.quality((*Service).Review))

	r.GET("/:id/job-checks", c.JobChecks)
	r.POST("/:id/job-checks", c.CheckJob)
	r.GET("/:id/job-checks/:check_id", c.JobFit)
	r.POST("/:id/job-checks/:check_id/tailor", c.Tailor)

	// Quality of one Portofolio activity: open to every user, not only Achiever.
	a := app.Group("/api/v1/portfolio/activities", auth...)
	a.GET("/:id/quality", c.quality((*Service).ActivityQuality))
	a.POST("/:id/quality", c.quality((*Service).ReviewActivity))

	p := app.Group("/api/v1/cv-photo", auth...)
	p.GET("", c.PhotoInfo)
	p.GET("/image", c.PhotoImage)
	p.PUT("", c.SavePhoto)
	p.DELETE("", c.DeletePhoto)
}
