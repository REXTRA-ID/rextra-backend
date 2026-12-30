package cv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const maxBody = 1 << 20

type Controller struct{ svc *Service }

func NewController(svc *Service) *Controller { return &Controller{svc: svc} }

// DocumentResponse is a draft plus how its PDF fits the page limit: Layout
// is the ATS one (kept for older apps), Layouts has both variants.
type DocumentResponse struct {
	*entity.CVDocument
	Layout  Layout            `json:"layout"`
	Layouts map[string]Layout `json:"layouts"`
}

func fail(ctx *gin.Context, err error) {
	var f Failure
	if !errors.As(err, &f) {
		f = dbFailure(err)
	}
	ctx.JSON(f.Status, gin.H{"success": false, "message": f.Message, "error": f.Code, "error_code": fmt.Sprintf("E%d", f.Status), "data": f.Data})
}

func ok(ctx *gin.Context, status int, data any) {
	ctx.JSON(status, gin.H{"success": true, "message": "ok", "data": data})
}

func user(ctx *gin.Context) (uuid.UUID, bool) {
	raw, err := utils.GetUserIdFromCtx(ctx)
	id, perr := uuid.Parse(raw)
	if err != nil || perr != nil {
		fail(ctx, Failure{Status: http.StatusUnauthorized, Code: "unauthorized", Message: "Silakan login ulang."})
		return uuid.Nil, false
	}
	return id, true
}

func docID(ctx *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(ctx.Param("id"))
	if err != nil {
		fail(ctx, notFound())
		return uuid.Nil, false
	}
	return id, true
}

func bind(ctx *gin.Context, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, maxBody))
	if err == nil {
		err = json.Unmarshal(body, v)
	}
	if err != nil {
		fail(ctx, invalid("format permintaan"))
		return false
	}
	return true
}

func withLayout(ctx *gin.Context, status int, doc *entity.CVDocument) {
	layouts := map[string]Layout{}
	for _, v := range []string{VariantATS, VariantProfessional} {
		// The photo does not change the size of the header, so no photo is needed to measure.
		layout, err := Measure(doc, v)
		if err != nil {
			fail(ctx, Failure{Status: http.StatusInternalServerError, Code: "pdf_failed", Message: "PDF belum bisa dibuat. Coba lagi."})
			return
		}
		layouts[v] = layout
	}
	ok(ctx, status, DocumentResponse{CVDocument: doc, Layout: layouts[VariantATS], Layouts: layouts})
}

func (c *Controller) Create(ctx *gin.Context) {
	uid, good := user(ctx)
	var req CreateRequest
	if !good || !bind(ctx, &req) {
		return
	}
	doc, created, err := c.svc.Create(ctx.Request.Context(), uid, req)
	if err != nil {
		fail(ctx, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	withLayout(ctx, status, doc)
}

func (c *Controller) List(ctx *gin.Context) {
	if uid, good := user(ctx); good {
		list, err := c.svc.List(ctx.Request.Context(), uid)
		if err != nil {
			fail(ctx, err)
			return
		}
		ok(ctx, http.StatusOK, list)
	}
}

func (c *Controller) Get(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	if !good {
		return
	}
	doc, err := c.svc.Get(ctx.Request.Context(), uid, id)
	if err != nil {
		fail(ctx, err)
		return
	}
	withLayout(ctx, http.StatusOK, doc)
}

func (c *Controller) Update(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	var req UpdateRequest
	if !good || !bind(ctx, &req) {
		return
	}
	doc, err := c.svc.Update(ctx.Request.Context(), uid, id, req)
	if err != nil {
		fail(ctx, err)
		return
	}
	withLayout(ctx, http.StatusOK, doc)
}

func (c *Controller) Delete(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	if !good {
		return
	}
	if err := c.svc.Delete(ctx.Request.Context(), uid, id); err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, nil)
}

func (c *Controller) PDFLink(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	if !good {
		return
	}
	var req struct {
		Variant string `json:"variant"`
	}
	if ctx.Request.ContentLength != 0 && !bind(ctx, &req) {
		return
	}
	link, err := c.svc.PDFLink(ctx.Request.Context(), uid, id, req.Variant)
	if err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, link)
}

// quality answers with a report: GET checks for free, POST uses an AI review.
func (c *Controller) quality(report func(*Service, context.Context, uuid.UUID, uuid.UUID) (Report, error)) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		uid, good := user(ctx)
		if !good {
			return
		}
		id, good := docID(ctx)
		if !good {
			return
		}
		r, err := report(c.svc, ctx.Request.Context(), uid, id)
		if err != nil {
			fail(ctx, err)
			return
		}
		ok(ctx, http.StatusOK, r)
	}
}

// CheckJob compares a pasted job ad with the CV; it uses one free check.
func (c *Controller) CheckJob(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	var req JobCheckRequest
	if !good || !bind(ctx, &req) {
		return
	}
	fit, err := c.svc.CheckJob(ctx.Request.Context(), uid, id, req)
	if err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, fit)
}

func (c *Controller) JobChecks(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	if !good {
		return
	}
	list, err := c.svc.JobChecks(ctx.Request.Context(), uid, id)
	if err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, list)
}

// JobFit takes ?position= for a job ad with more than one position.
func (c *Controller) JobFit(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	if !good {
		return
	}
	checkID, err := uuid.Parse(ctx.Param("check_id"))
	position, perr := strconv.Atoi(ctx.DefaultQuery("position", "0"))
	if err != nil || perr != nil {
		fail(ctx, Failure{Status: http.StatusNotFound, Code: "not_found", Message: "Hasil cek lowongan tidak ditemukan."})
		return
	}
	fit, err := c.svc.JobFit(ctx.Request.Context(), uid, id, checkID, position)
	if err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, fit)
}

// Tailor makes a CV version for one position of a checked job ad; it costs tokens.
func (c *Controller) Tailor(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	id, good := docID(ctx)
	var req TailorRequest
	if !good || !bind(ctx, &req) {
		return
	}
	checkID, err := uuid.Parse(ctx.Param("check_id"))
	if err != nil {
		fail(ctx, Failure{Status: http.StatusNotFound, Code: "not_found", Message: "Hasil cek lowongan tidak ditemukan."})
		return
	}
	doc, created, err := c.svc.TailorJob(ctx.Request.Context(), uid, id, checkID, req)
	if err != nil {
		fail(ctx, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	withLayout(ctx, status, doc)
}

// Download serves the PDF of a signed link; it needs no login.
func (c *Controller) Download(ctx *gin.Context) {
	out, name, err := c.svc.PDFByToken(ctx.Request.Context(), ctx.Query("token"))
	if err != nil {
		fail(ctx, err)
		return
	}
	ctx.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	ctx.Header("Cache-Control", "no-store")
	ctx.Data(http.StatusOK, "application/pdf", out)
}

func (c *Controller) PhotoInfo(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	info, err := c.svc.PhotoInfo(ctx.Request.Context(), uid)
	if err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, info)
}

// PhotoImage serves the owner's photo for the app's preview.
func (c *Controller) PhotoImage(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	img, err := c.svc.PhotoImage(ctx.Request.Context(), uid)
	if err != nil {
		fail(ctx, err)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Data(http.StatusOK, "image/jpeg", img)
}

// SavePhoto takes multipart "photo" plus the checklist fields formal,
// plain_background and not_selfie ("true" or "false").
func (c *Controller) SavePhoto(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	// Room for the 5 MB photo plus the form fields; a bigger body is cut off
	// and then rejected as too large.
	ctx.Request.Body = http.MaxBytesReader(ctx.Writer, ctx.Request.Body, MaxPhotoBytes+(64<<10))
	fh, err := ctx.FormFile("photo")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(ctx, photoFailure(http.StatusRequestEntityTooLarge, "photo_too_large", "Ukuran foto maksimal 5 MB."))
			return
		}
		fail(ctx, photoFailure(http.StatusBadRequest, "photo_missing", "Pilih foto dulu."))
		return
	}
	if fh.Size > MaxPhotoBytes {
		fail(ctx, photoFailure(http.StatusRequestEntityTooLarge, "photo_too_large", "Ukuran foto maksimal 5 MB."))
		return
	}
	file, err := fh.Open()
	if err != nil {
		fail(ctx, photoFailure(http.StatusBadRequest, "photo_missing", "Pilih foto dulu."))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxPhotoBytes+1))
	if err != nil {
		fail(ctx, photoFailure(http.StatusBadRequest, "photo_missing", "Pilih foto dulu."))
		return
	}
	checks := PhotoChecks{
		Formal:          ctx.PostForm("formal") == "true",
		PlainBackground: ctx.PostForm("plain_background") == "true",
		NotSelfie:       ctx.PostForm("not_selfie") == "true",
	}
	info, err := c.svc.SavePhoto(ctx.Request.Context(), uid, data, checks)
	if err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, info)
}

func (c *Controller) DeletePhoto(ctx *gin.Context) {
	uid, good := user(ctx)
	if !good {
		return
	}
	if err := c.svc.DeletePhoto(ctx.Request.Context(), uid); err != nil {
		fail(ctx, err)
		return
	}
	ok(ctx, http.StatusOK, nil)
}
