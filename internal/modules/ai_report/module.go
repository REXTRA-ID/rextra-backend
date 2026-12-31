// Package ai_report takes complaints about results written by the AI.
package ai_report

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/response"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxNote      = 500
	maxReference = 100
	maxContent   = 4000
	maxPerDay    = 20
)

var (
	features = []string{"riasec", "ikigai", "cv_draft", "cv_review", "activity_review", "job_check", "cv_tailor"}
	reasons  = []string{"harmful", "false", "irrelevant", "other"}
)

type service struct{ db *gorm.DB }

func InitModule(server *gin.Engine, db *gorm.DB, m middleware.Middleware) {
	s := service{db}
	server.POST("/api/v1/ai-reports", m.Authenticate(), handle("send report", s.create))
	admin := server.Group("/api/v1/admin/ai-reports", m.Authenticate(), m.OnlyAllow("ADMIN"))
	admin.GET("", handle("get reports", s.list))
	admin.PATCH("/:id", handle("update report", s.update))
}

func handle(what string, fn func(*gin.Context) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		data, err := fn(c)
		if err != nil {
			response.NewFailed("failed "+what, err).Send(c)
			return
		}
		response.NewSuccess("success "+what, data).Send(c)
	}
}

type input struct {
	Feature   string `json:"feature"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
	Note      string `json:"note"`
	Content   string `json:"content"`
}

func clean(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\x00", "")) }

func (in *input) check() error {
	in.Reference, in.Note, in.Content = clean(in.Reference), clean(in.Note), clean(in.Content)
	switch {
	case !slices.Contains(features, in.Feature):
		return myerror.Invalid("Fitur yang dilaporkan tidak dikenal.")
	case !slices.Contains(reasons, in.Reason):
		return myerror.Invalid("Pilih alasan laporanmu.")
	case in.Reason == "other" && in.Note == "":
		return myerror.Invalid("Tulis dulu apa yang salah.")
	case utf8.RuneCountInString(in.Note) > maxNote:
		return myerror.Invalid("Catatan maksimal %d karakter.", maxNote)
	case utf8.RuneCountInString(in.Reference) > maxReference:
		return myerror.Invalid("Rujukan maksimal %d karakter.", maxReference)
	case in.Content == "":
		return myerror.Invalid("Hasil yang dilaporkan kosong.")
	}
	if r := []rune(in.Content); len(r) > maxContent {
		in.Content = string(r[:maxContent])
	}
	return nil
}

func (s service) create(c *gin.Context) (any, error) {
	raw, err := utils.GetUserIdFromCtx(c)
	if err != nil {
		return nil, myerror.InvalidRequest(err)
	}
	userID, err := uuid.Parse(raw)
	if err != nil {
		return nil, myerror.InvalidRequest(err)
	}
	var in input
	if err := c.ShouldBindJSON(&in); err != nil {
		return nil, myerror.InvalidRequest(err)
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	db, now := s.db.WithContext(c), time.Now()
	var today int64
	if err := db.Model(&entity.AIReport{}).Where("user_id = ? AND created_at > ?", userID, now.Add(-24*time.Hour)).Count(&today).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	if today >= maxPerDay {
		return nil, myerror.Invalid("Laporanmu hari ini sudah %d. Coba lagi besok.", maxPerDay)
	}
	report := entity.AIReport{ID: uuid.New(), UserID: userID, Feature: in.Feature, Reference: in.Reference, Reason: in.Reason,
		Note: in.Note, Content: in.Content, Status: entity.AIReportOpen, CreatedAt: now}
	if err := db.Create(&report).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	return gin.H{"id": report.ID}, nil
}

// list shows the newest reports first; ?status=open|resolved, ?page, ?limit.
func (s service) list(c *gin.Context) (any, error) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	page = max(page, 1)
	if limit < 1 || limit > 100 {
		limit = 20
	}
	q := s.db.WithContext(c).Model(&entity.AIReport{})
	if status := c.Query("status"); status != "" {
		q = q.Where("status = ?", status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	reports := []entity.AIReport{}
	if err := q.Order("created_at DESC, id").Offset((page - 1) * limit).Limit(limit).Find(&reports).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	return gin.H{"reports": reports, "total": total, "page": page, "limit": limit}, nil
}

func (s service) update(c *gin.Context) (any, error) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return nil, myerror.InvalidRequest(err)
	}
	var in struct {
		Status string `json:"status" binding:"required,oneof=open resolved"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		return nil, myerror.InvalidRequest(err)
	}
	values := map[string]any{"status": in.Status, "resolved_at": nil}
	if in.Status == entity.AIReportResolved {
		values["resolved_at"] = time.Now()
	}
	res := s.db.WithContext(c).Model(&entity.AIReport{}).Where("id = ?", id).Updates(values)
	if res.Error != nil {
		return nil, myerror.DatabaseError(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, myerror.RecordNotFound("laporan")
	}
	return gin.H{"id": id, "status": in.Status}, nil
}
