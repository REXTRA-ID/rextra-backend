package cv

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// MaxJobChecks is how many job ads one draft may be compared with for
	// free (decided 29-12-2026).
	MaxJobChecks = 3
	// maxJobReads also counts texts that were no job ad: they do not use a
	// free check, but they do cost an AI call.
	maxJobReads = 10

	minJobText = 100
	maxJobText = 8000
)

type JobCheckRequest struct {
	RequestID string `json:"request_id"`
	Text      string `json:"text"`
}

// JobFit compares one position of a job ad with the CV as it is now. It has
// no percentage: it says what the CV shows, not the chance of an interview.
type JobFit struct {
	ID           uuid.UUID `json:"id"`
	CreatedAt    time.Time `json:"created_at"`
	Company      string    `json:"company"`
	Positions    []string  `json:"positions"`
	Position     int       `json:"position"`
	Requirements []JobItem `json:"requirements"`
	Met          int       `json:"met"`
	Total        int       `json:"total"` // without the ones the user must check
	Enough       bool      `json:"enough"`
	// AsksPayment warns about a possible scam; false does not mean safe.
	AsksPayment     bool   `json:"asks_payment"`
	Language        string `json:"language"`
	LanguageDiffers bool   `json:"language_differs"`
	AdText          string `json:"ad_text"`
	// Tailor says whether a CV version can be made: TailorReady,
	// TailorNoEvidence, or TailorIsVersion when this CV is that version.
	Tailor     string `json:"tailor"`
	TailorCost int64  `json:"tailor_cost"`
	VersionID  string `json:"version_id"` // the latest version made, or empty
	ChecksLeft int    `json:"checks_left"`
	CheckLimit int    `json:"check_limit"`
}

type JobCheckSummary struct {
	ID        uuid.UUID `json:"id"`
	Company   string    `json:"company"`
	Positions []string  `json:"positions"`
	CreatedAt time.Time `json:"created_at"`
}

type JobCheckList struct {
	Checks     []JobCheckSummary `json:"checks"`
	ChecksLeft int               `json:"checks_left"`
	CheckLimit int               `json:"check_limit"`
}

var onlyLink = regexp.MustCompile(`(?i)^(https?://|www\.)\S+$`)

func (r *JobCheckRequest) validate() error {
	if _, err := uuid.Parse(r.RequestID); err != nil {
		return invalid("request_id")
	}
	r.Text = strings.TrimSpace(strings.ReplaceAll(r.Text, "\x00", ""))
	if onlyLink.MatchString(r.Text) {
		return Failure{Status: http.StatusUnprocessableEntity, Code: "job_text_link",
			Message: "Tautan belum bisa dibaca. Buka lowongannya, lalu salin dan tempel teksnya di sini."}
	}
	if n := utf8.RuneCountInString(r.Text); n < minJobText || n > maxJobText {
		return Failure{Status: http.StatusUnprocessableEntity, Code: "job_text_length",
			Message: fmt.Sprintf("Teks lowongan harus %d sampai %d karakter.", minJobText, maxJobText)}
	}
	return nil
}

func titles(p entity.CVJobPositions) []string {
	out := make([]string, 0, len(p))
	for _, x := range p {
		out = append(out, x.Title)
	}
	return out
}

func checksLeft(doc *entity.CVDocument) int {
	if doc.JobReads >= maxJobReads {
		return 0
	}
	return max(0, MaxJobChecks-doc.JobChecksUsed)
}

func fitOf(check *entity.CVJobCheck, doc *entity.CVDocument, activities []entity.PortfolioActivity, position int) JobFit {
	f := JobFit{ID: check.ID, CreatedAt: check.CreatedAt, Company: check.Company, Positions: titles(check.Positions),
		Position: position, Requirements: []JobItem{}, AsksPayment: asksForPayment(check.AdText), Language: check.Language,
		LanguageDiffers: check.Language != "" && check.Language != doc.Language, AdText: check.AdText,
		ChecksLeft: checksLeft(doc), CheckLimit: MaxJobChecks, Tailor: TailorNoEvidence, TailorCost: TailorCost}
	if doc.Job != nil && doc.Job.CheckID == check.ID {
		f.Tailor = TailorIsVersion
	} else if _, reqs := evidence(doc, activities, check.Positions[position].Requirements); proven(reqs) {
		f.Tailor = TailorReady
	}
	for _, r := range check.Positions[position].Requirements {
		it := matchRequirement(r, doc, activities)
		f.Requirements = append(f.Requirements, it)
		if it.Status != JobSelf {
			f.Total++
		}
		if it.Status == JobInCV {
			f.Met++
		}
	}
	f.Enough = f.Total > 0 && float64(f.Met)/float64(f.Total) >= enoughShare
	return f
}

func (s *Service) jobByRequest(ctx context.Context, userID, docID uuid.UUID, requestID string) (*entity.CVJobCheck, error) {
	var check entity.CVJobCheck
	err := s.db.WithContext(ctx).Where("user_id = ? AND cv_document_id = ? AND request_id = ?", userID, docID, requestID).First(&check).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &check, nil
}

// CheckJob reads a pasted job ad with the AI and compares it with the CV. It
// is free within the limits; an AI failure uses nothing and a repeated
// request_id returns the first check.
func (s *Service) CheckJob(ctx context.Context, userID, docID uuid.UUID, req JobCheckRequest) (JobFit, error) {
	if err := req.validate(); err != nil {
		return JobFit{}, err
	}
	if _, err := s.Get(ctx, userID, docID); err != nil {
		return JobFit{}, err
	}
	// A reading that is paid for is kept even if the app stops waiting.
	ctx = context.WithoutCancel(ctx)
	if check, err := s.jobByRequest(ctx, userID, docID, req.RequestID); err != nil {
		return JobFit{}, dbFailure(err)
	} else if check != nil {
		return s.JobFit(ctx, userID, docID, check.ID, 0)
	}
	if err := s.adultOnly(ctx, userID); err != nil {
		return JobFit{}, err
	}
	if s.jobs == nil {
		return JobFit{}, Failure{Status: http.StatusServiceUnavailable, Code: "cv_unavailable", Message: "Cek lowongan belum tersedia."}
	}

	// Reserved first, so parallel requests cannot exceed the limits.
	counters := func(where string, args ...any) *gorm.DB {
		return s.db.WithContext(ctx).Model(&entity.CVDocument{}).Where("id = ? AND user_id = ?", docID, userID).Where(where, args...)
	}
	res := counters("job_checks_used < ? AND job_reads < ?", MaxJobChecks, maxJobReads).
		UpdateColumns(map[string]any{"job_checks_used": gorm.Expr("job_checks_used + 1"), "job_reads": gorm.Expr("job_reads + 1")})
	if res.Error != nil {
		return JobFit{}, dbFailure(res.Error)
	}
	if res.RowsAffected == 0 {
		return JobFit{}, Failure{Status: http.StatusConflict, Code: "job_check_limit",
			Message: fmt.Sprintf("Jatah cek lowongan untuk draf ini sudah habis (%d lowongan). Hasil yang lama tetap bisa dibuka. Draf CV baru mendapat jatah baru.", MaxJobChecks)}
	}
	giveBack := func(columns ...string) {
		values := map[string]any{}
		for _, c := range columns {
			values[c] = gorm.Expr("GREATEST(" + c + " - 1, 0)")
		}
		counters("TRUE").UpdateColumns(values)
	}

	answer, err := s.jobs.ReadJob(ctx, AIJobRequest{Text: maskContacts(req.Text)})
	if err != nil {
		giveBack("job_checks_used", "job_reads")
		return JobFit{}, Failure{Status: http.StatusServiceUnavailable, Code: "cv_ai_unavailable",
			Message: "Lowongan belum bisa dibaca. Jatah cekmu tidak berkurang. Coba lagi sebentar."}
	}
	if len(answer.Positions) == 0 {
		giveBack("job_checks_used")
		return JobFit{}, Failure{Status: http.StatusUnprocessableEntity, Code: "job_not_found",
			Message: "Syarat lowongan tidak ditemukan di teks ini. Jatah cekmu tidak berkurang. Tempel bagian kualifikasi atau persyaratannya."}
	}
	check := entity.CVJobCheck{ID: uuid.New(), UserID: userID, RequestID: req.RequestID, CVDocumentID: docID,
		Company: answer.Company, Language: answer.Language, AdText: req.Text, Positions: answer.Positions, CreatedAt: s.now()}
	res = s.db.WithContext(ctx).Omit("Document").Clauses(clause.OnConflict{DoNothing: true}).Create(&check)
	if res.Error != nil {
		giveBack("job_checks_used", "job_reads")
		return JobFit{}, dbFailure(res.Error)
	}
	if res.RowsAffected == 0 {
		// The same request finished first.
		giveBack("job_checks_used", "job_reads")
		first, err := s.jobByRequest(ctx, userID, docID, req.RequestID)
		if err != nil || first == nil {
			return JobFit{}, dbFailure(err)
		}
		check.ID = first.ID
	}
	return s.JobFit(ctx, userID, docID, check.ID, 0)
}

// JobChecks lists the job ads compared with one draft, newest first.
func (s *Service) JobChecks(ctx context.Context, userID, docID uuid.UUID) (JobCheckList, error) {
	doc, err := s.Get(ctx, userID, docID)
	if err != nil {
		return JobCheckList{}, err
	}
	var checks []entity.CVJobCheck
	if err := s.db.WithContext(ctx).Omit("ad_text").Where("cv_document_id = ? AND user_id = ?", docID, userID).
		Order("created_at DESC").Find(&checks).Error; err != nil {
		return JobCheckList{}, dbFailure(err)
	}
	out := JobCheckList{Checks: []JobCheckSummary{}, ChecksLeft: checksLeft(doc), CheckLimit: MaxJobChecks}
	for _, c := range checks {
		out.Checks = append(out.Checks, JobCheckSummary{ID: c.ID, Company: c.Company, Positions: titles(c.Positions), CreatedAt: c.CreatedAt})
	}
	return out, nil
}

// JobFit compares a saved job ad with the CV and Portofolio as they are now;
// it costs nothing.
func (s *Service) JobFit(ctx context.Context, userID, docID, checkID uuid.UUID, position int) (JobFit, error) {
	doc, check, activities, err := s.loadJob(ctx, userID, docID, checkID, position)
	if err != nil {
		return JobFit{}, err
	}
	f := fitOf(check, doc, activities, position)
	var made []entity.CVDocument
	if err := s.db.WithContext(ctx).Select("id").
		Where("user_id = ? AND job->>'source_check_id' = ? AND job->>'source_position' = ?", userID, checkID.String(), strconv.Itoa(position)).
		Order("created_at DESC").Limit(1).Find(&made).Error; err != nil {
		return JobFit{}, dbFailure(err)
	}
	if len(made) > 0 {
		f.VersionID = made[0].ID.String()
	}
	return f, nil
}

func (s *Service) loadJob(ctx context.Context, userID, docID, checkID uuid.UUID, position int) (*entity.CVDocument, *entity.CVJobCheck, []entity.PortfolioActivity, error) {
	doc, err := s.Get(ctx, userID, docID)
	if err != nil {
		return nil, nil, nil, err
	}
	db := s.db.WithContext(ctx)
	var check entity.CVJobCheck
	err = db.Where("id = ? AND cv_document_id = ? AND user_id = ?", checkID, docID, userID).First(&check).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (position < 0 || position >= len(check.Positions))) {
		return nil, nil, nil, Failure{Status: http.StatusNotFound, Code: "not_found", Message: "Hasil cek lowongan tidak ditemukan."}
	}
	if err != nil {
		return nil, nil, nil, dbFailure(err)
	}
	var activities []entity.PortfolioActivity
	if err := db.Where("user_id = ?", userID).Order("start_date DESC, created_at DESC").Limit(maxActivities).Find(&activities).Error; err != nil {
		return nil, nil, nil, dbFailure(err)
	}
	return doc, &check, activities, nil
}
