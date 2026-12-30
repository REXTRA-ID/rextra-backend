package photo

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var profileShape = Shape{
	Width: 512, Height: 512,
	TooSmall: "Resolusi foto minimal 512×512 piksel.",
	Ratio:    "Foto harus dipotong persegi.",
}

func InitModule(server *gin.Engine, photos *Storage, m middleware.Middleware) {
	Register(server, photos, m.Authenticate())
}

// Register mounts the profile photo, which only its owner can see.
func Register(app *gin.Engine, photos *Storage, auth ...gin.HandlerFunc) {
	c := profile{photos}
	r := app.Group("/api/v1/profile-photo", auth...)
	r.GET("/image", c.image)
	r.PUT("", c.save)
	r.DELETE("", c.remove)
}

type profile struct{ photos *Storage }

func fail(ctx *gin.Context, err error) {
	var f Failure
	if !errors.As(err, &f) {
		f = Failure{http.StatusInternalServerError, "server_error", "Terjadi gangguan. Coba lagi sebentar."}
	}
	ctx.JSON(f.Status, gin.H{"success": false, "message": f.Message, "error": f.Code, "error_code": fmt.Sprintf("E%d", f.Status), "data": nil})
}

func done(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{"success": true, "message": "ok", "data": nil})
}

func owner(ctx *gin.Context) (uuid.UUID, bool) {
	raw, err := utils.GetUserIdFromCtx(ctx)
	id, perr := uuid.Parse(raw)
	if err != nil || perr != nil {
		fail(ctx, Failure{http.StatusUnauthorized, "unauthorized", "Silakan login ulang."})
		return uuid.Nil, false
	}
	return id, true
}

func (c profile) image(ctx *gin.Context) {
	uid, good := owner(ctx)
	if !good {
		return
	}
	img, err := c.photos.Load(ctx.Request.Context(), Profile, uid)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = Failure{http.StatusNotFound, "photo_not_found", "Belum ada foto profil."}
	}
	if err != nil {
		fail(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Data(http.StatusOK, "image/jpeg", img)
}

func (c profile) save(ctx *gin.Context) {
	uid, good := owner(ctx)
	if !good {
		return
	}
	data, err := FormFile(ctx)
	if err == nil {
		data, err = Prepare(data, profileShape)
	}
	if err != nil {
		fail(ctx, err)
		return
	}
	// Microseconds, as PostgreSQL keeps them.
	row := entity.ProfilePhoto{UserID: uid, UpdatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	err = c.photos.Save(ctx.Request.Context(), Profile, data, func(tx *gorm.DB, image []byte, key *string) error {
		row.Image, row.ObjectKey = image, key
		return tx.Omit(clause.Associations).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"image", "object_key", "updated_at"}),
		}).Create(&row).Error
	})
	if err != nil {
		fail(ctx, err)
		return
	}
	done(ctx)
}

func (c profile) remove(ctx *gin.Context) {
	uid, good := owner(ctx)
	if !good {
		return
	}
	if err := c.photos.DB.WithContext(ctx.Request.Context()).Where("user_id = ?", uid).Delete(&entity.ProfilePhoto{}).Error; err != nil {
		fail(ctx, err)
		return
	}
	done(ctx)
}
