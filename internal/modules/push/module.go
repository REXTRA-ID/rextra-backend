// Package push sends phone notifications through Firebase Cloud Messaging:
// payment results, paid plans about to end, and activity deadlines.
package push

import (
	"context"
	"log"
	"os"
	"time"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/gcloud"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// maxDevices per account; the oldest phones make room.
const maxDevices = 10

// InitModule starts the sender when FCM_PROJECT_ID is set. It must be the
// project the app itself uses: a phone's token only works there. A wrong
// configuration never stops the server.
func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	c := controller{devices{db: db}}
	if project := os.Getenv("FCM_PROJECT_ID"); project == "" {
		log.Println("[PUSH] off: FCM_PROJECT_ID not set")
	} else if s, err := newFCM(context.Background(), project); err != nil {
		log.Printf("[PUSH] off: %v", err)
	} else {
		c.devices.project = project
		go worker{db: db, sender: s, project: project}.run(context.Background())
		log.Printf("[PUSH] sending from project %s", project)
	}
	r := server.Group("/api/v1/push")
	r.GET("/config", m.Authenticate(), c.config)
	r.PUT("/device", m.Authenticate(), c.register)
	// Part of signing out, which everyone may do.
	r.DELETE("/device", m.AuthenticateAnyAge(), c.unregister)
}

func newFCM(ctx context.Context, project string) (sender, error) {
	app, err := gcloud.App(ctx, project, "FCM_SERVICE_ACCOUNT_KEY", "FIRESTORE_SERVICE_ACCOUNT_KEY")
	if err != nil {
		return nil, err
	}
	client, err := app.Messaging(ctx)
	if err != nil {
		return nil, err
	}
	return fcm{client}, nil
}

type devices struct {
	db      *gorm.DB
	project string
}

// save links a phone to the account that is logged in on it now.
func (d devices) save(ctx context.Context, userID, token, project, platform string, now time.Time) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return err
	}
	return d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Also drops what was sent to the previous owner.
		if err := tx.Where("token = ? AND (user_id <> ? OR project_id <> ?)", token, uid, project).Delete(&entity.PushDevice{}).Error; err != nil {
			return err
		}
		row := entity.PushDevice{Token: token, UserID: uid, ProjectID: project, Platform: platform, CreatedAt: now}
		if err := tx.Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM push_devices WHERE user_id = ? AND token NOT IN (
			SELECT token FROM push_devices WHERE user_id = ? ORDER BY token = ? DESC, created_at DESC LIMIT ?)`, uid, uid, token, maxDevices).Error
	})
}

func (d devices) remove(ctx context.Context, userID, token string) error {
	return d.db.WithContext(ctx).Where("token = ? AND user_id = ?", token, userID).Delete(&entity.PushDevice{}).Error
}

type controller struct{ devices devices }

type deviceRequest struct {
	Token     string `json:"token" binding:"required,max=4096"`
	ProjectID string `json:"project_id" binding:"required"`
	Platform  string `json:"platform" binding:"required,oneof=android ios"`
}

func (c controller) config(ctx *gin.Context) {
	response.NewSuccess("push config", gin.H{"enabled": c.devices.project != "", "project_id": c.devices.project}).Send(ctx)
}

func (c controller) register(ctx *gin.Context) {
	var req deviceRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed register device", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	if c.devices.project == "" || req.ProjectID != c.devices.project {
		response.NewFailed("failed register device", myerror.New("Notifikasi belum bisa dipakai di aplikasi ini.", myerror.Error_InvalidRequest)).Send(ctx)
		return
	}
	if err := c.devices.save(ctx, ctx.GetString("user_id"), req.Token, req.ProjectID, req.Platform, time.Now()); err != nil {
		response.NewFailed("failed register device", myerror.DatabaseError(err)).Send(ctx)
		return
	}
	response.NewSuccess("device registered", nil).Send(ctx)
}

func (c controller) unregister(ctx *gin.Context) {
	var req struct {
		Token string `json:"token" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.NewFailed("failed remove device", myerror.InvalidRequest(err)).Send(ctx)
		return
	}
	if err := c.devices.remove(ctx, ctx.GetString("user_id"), req.Token); err != nil {
		response.NewFailed("failed remove device", myerror.DatabaseError(err)).Send(ctx)
		return
	}
	response.NewSuccess("device removed", nil).Send(ctx)
}
