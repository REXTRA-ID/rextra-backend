// Package cv is the CV Generator: AI drafts paid with tokens, edits, and the
// ATS PDF (docs/superpowers/plans/2026-12-29-cv-ats.md).
package cv

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/photo"
	"rextra-backend/internal/modules/token/expiry"
	"rextra-backend/internal/pkg/weblink"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// Cost is the price of one AI draft in tokens (decided 29-12-2026).
	Cost int64 = 5
	// MinActivities is the least Portofolio activities a draft needs.
	MinActivities = 3
	maxActivities = 40
	maxLinks      = 4
	maxBullets    = 6
	feature       = "CV_GENERATOR"
)

// Failure is an error the app shows: Code is stable, Message is Indonesian.
type Failure struct {
	Status  int
	Code    string
	Message string
	Data    any
}

func (f Failure) Error() string { return f.Message }

func invalid(format string, args ...any) Failure {
	return Failure{Status: http.StatusBadRequest, Code: "invalid_request", Message: "Data CV tidak valid: " + fmt.Sprintf(format, args...)}
}

func notFound() Failure {
	return Failure{Status: http.StatusNotFound, Code: "not_found", Message: "CV tidak ditemukan."}
}

func dbFailure(err error) Failure {
	return Failure{Status: http.StatusInternalServerError, Code: "server_error", Message: "Terjadi gangguan. Coba lagi sebentar.", Data: nil}
}

// Sections group Portofolio categories into the CV's standard headings (R1, R2).
var Sections = map[string]string{
	"Magang": "experience", "Studi Independen": "experience",
	"Proyek": "project", "Lomba": "project",
	"Organisasi Intra Kampus": "organization", "Organisasi Ekstra Kampus": "organization",
	"Kepanitiaan": "organization", "Relawan": "organization",
	"Kursus / Pelatihan": "certification", "Sertifikasi": "certification",
}

var linkLabels = map[string]string{
	"linkedin": "LinkedIn", "github": "GitHub", "gitlab": "GitLab", "kaggle": "Kaggle",
	"behance": "Behance", "dribbble": "Dribbble", "instagram": "Instagram", "tiktok": "TikTok",
	"x": "X", "youtube": "YouTube", "medium": "Medium", "portfolio": "Portofolio", "other": "Situs",
}

var month = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

type CreateRequest struct {
	RequestID      string                    `json:"request_id"`
	Language       string                    `json:"language"`
	TargetPosition string                    `json:"target_position"`
	City           string                    `json:"city"`
	Education      []entity.CVEducation      `json:"education"`
	Skills         entity.CVSkills           `json:"skills"`
	Languages      []entity.CVSpokenLanguage `json:"languages"`
}

type UpdateRequest struct {
	Title   string           `json:"title"`
	Content entity.CVContent `json:"content"`
}

type Summary struct {
	ID             uuid.UUID `json:"id"`
	Title          string    `json:"title"`
	Language       string    `json:"language"`
	TargetPosition string    `json:"target_position"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// ForJob marks a version made for one job ad; Company may be unknown.
	ForJob  bool   `json:"for_job"`
	Company string `json:"company"`
}

type Service struct {
	db     *gorm.DB
	ai     Drafter // nil when REXTRA-AI is not configured
	scorer Scorer  // same
	jobs   JobReader
	tailor Tailor
	photos *photo.Storage
	now    func() time.Time
}

func NewService(db *gorm.DB, ai Drafter) *Service {
	scorer, _ := ai.(Scorer)
	jobs, _ := ai.(JobReader)
	tailor, _ := ai.(Tailor)
	return &Service{db: db, photos: &photo.Storage{DB: db}, ai: ai, scorer: scorer, jobs: jobs, tailor: tailor, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

func tooLong(s string, max int) bool { return utf8.RuneCountInString(s) > max }

func checkMonth(field, v string, required bool) error {
	if v == "" && !required {
		return nil
	}
	if !month.MatchString(v) {
		return invalid("%s harus berformat YYYY-MM", field)
	}
	return nil
}

func checkEducation(list []entity.CVEducation) error {
	if len(list) > 5 {
		return invalid("pendidikan maksimal 5")
	}
	for _, e := range list {
		if strings.TrimSpace(e.Level) == "" || tooLong(e.Level, 30) || tooLong(e.Institution, 150) || tooLong(e.Program, 150) || tooLong(e.GPA, 10) {
			return invalid("pendidikan")
		}
		if err := checkMonth("pendidikan.start", e.Start, false); err != nil {
			return err
		}
		if err := checkMonth("pendidikan.end", e.End, false); err != nil {
			return err
		}
	}
	return nil
}

func checkSkills(s entity.CVSkills, langs []entity.CVSpokenLanguage) error {
	for _, list := range [][]string{s.Hard, s.Tools, s.Soft} {
		if len(list) > 20 {
			return invalid("skill maksimal 20 per kelompok")
		}
		for _, v := range list {
			if strings.TrimSpace(v) == "" || tooLong(v, 60) {
				return invalid("skill")
			}
		}
	}
	if len(langs) > 6 {
		return invalid("bahasa maksimal 6")
	}
	for _, l := range langs {
		if strings.TrimSpace(l.Name) == "" || tooLong(l.Name, 40) || tooLong(l.Level, 40) {
			return invalid("bahasa")
		}
	}
	return nil
}

func (r *CreateRequest) validate() error {
	if _, err := uuid.Parse(r.RequestID); err != nil {
		return invalid("request_id")
	}
	if r.Language != "id" && r.Language != "en" {
		return invalid("bahasa CV harus id atau en")
	}
	r.TargetPosition = strings.TrimSpace(r.TargetPosition)
	if r.TargetPosition == "" || tooLong(r.TargetPosition, 150) {
		return invalid("posisi target wajib diisi (maksimal 150 karakter)")
	}
	r.City = strings.TrimSpace(r.City)
	if tooLong(r.City, 100) {
		return invalid("kota maksimal 100 karakter")
	}
	if err := checkEducation(r.Education); err != nil {
		return err
	}
	return checkSkills(r.Skills, r.Languages)
}

func monthOf(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01")
}

// originalBullets turns the user's own text into bullets when the AI wrote none.
func originalBullets(a entity.PortfolioActivity) []string {
	var out []string
	for _, block := range []string{a.Activities, a.Outcomes} {
		for _, line := range strings.FieldsFunc(block, func(r rune) bool { return r == '\n' }) {
			for _, s := range strings.Split(line, ". ") {
				s = strings.Trim(strings.TrimSpace(s), "-•*. ")
				if s == "" {
					continue
				}
				if r := []rune(s); len(r) > 300 {
					s = string(r[:300])
				}
				out = append(out, s)
				if len(out) == 4 {
					return out
				}
			}
		}
	}
	return out
}

func sectionOf(category string) string {
	if s, ok := Sections[category]; ok {
		return s
	}
	return "organization"
}

func (s *Service) byRequest(db *gorm.DB, userID uuid.UUID, requestID string) (*entity.CVDocument, error) {
	var doc entity.CVDocument
	err := db.Where("user_id = ? AND request_id = ?", userID, requestID).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

func insufficient(balance, cost int64) Failure {
	return Failure{
		Status: http.StatusPaymentRequired, Code: "insufficient_tokens",
		Message: fmt.Sprintf("Token belum cukup. Butuh %d token, saldomu %d.", cost, balance),
		Data:    map[string]any{"balance": balance, "required": cost},
	}
}

// Create checks access and balance, asks the AI for a draft without holding
// any lock, then charges the tokens and saves the draft in one transaction.
// An AI failure costs nothing. A repeated request_id returns the first draft.
func (s *Service) Create(ctx context.Context, userID uuid.UUID, req CreateRequest) (*entity.CVDocument, bool, error) {
	if err := req.validate(); err != nil {
		return nil, false, err
	}
	db := s.db.WithContext(ctx)
	if doc, err := s.byRequest(db, userID, req.RequestID); err != nil {
		return nil, false, dbFailure(err)
	} else if doc != nil {
		return doc, false, nil
	}
	if err := s.aiAllowed(ctx, userID); err != nil {
		return nil, false, err
	}

	var persona entity.Persona
	if err := db.Where("user_id = ?", userID).First(&persona).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, dbFailure(err)
	}
	if persona.PersonaType != entity.Achiever {
		return nil, false, Failure{Status: http.StatusForbidden, Code: "achiever_required", Message: "CV Generator terbuka setelah kamu menjadi Achiever."}
	}
	var activities []entity.PortfolioActivity
	if err := db.Where("user_id = ?", userID).Order("start_date DESC, created_at DESC").Limit(maxActivities).Find(&activities).Error; err != nil {
		return nil, false, dbFailure(err)
	}
	if len(activities) < MinActivities {
		return nil, false, Failure{Status: http.StatusUnprocessableEntity, Code: "activities_required",
			Message: fmt.Sprintf("Tambahkan minimal %d kegiatan di Portofolio dulu.", MinActivities)}
	}
	if len(req.Education) == 0 {
		return nil, false, Failure{Status: http.StatusUnprocessableEntity, Code: "education_required",
			Message: "Simpan data pendidikanmu di Jejak Studi dulu."}
	}
	if s.ai == nil {
		return nil, false, Failure{Status: http.StatusServiceUnavailable, Code: "cv_unavailable", Message: "CV Generator belum tersedia."}
	}
	var wallet entity.TokenWallet
	if err := db.Where("user_id = ?", userID).First(&wallet).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, dbFailure(err)
	}
	if wallet.Balance < Cost {
		return nil, false, insufficient(wallet.Balance, Cost)
	}

	aiReq := AIDraftRequest{Language: req.Language, TargetPosition: req.TargetPosition, Education: aiEducation(req.Education)}
	for _, a := range activities {
		aiReq.Activities = append(aiReq.Activities, AIActivity{
			ID: a.ID.String(), Category: a.Category, Name: a.Name, Role: a.Role, Organization: a.Organization,
			Start: a.StartDate.Format("2006-01"), End: monthOf(a.EndDate), Activities: a.Activities, Outcomes: a.Outcomes,
		})
	}
	draft, err := s.ai.Draft(ctx, aiReq)
	if err != nil {
		return nil, false, Failure{Status: http.StatusServiceUnavailable, Code: "cv_ai_unavailable",
			Message: "Draf CV belum bisa dibuat. Token tidak terpotong. Coba lagi sebentar."}
	}

	doc, err := s.newDocument(db, userID, req, activities, draft)
	if err != nil {
		return nil, false, dbFailure(err)
	}
	return s.pay(ctx, doc, Cost, "CV Generator — draf CV", nil)
}

// pay charges the tokens and saves the document in one transaction; also saves
// more rows with it. A request_id that was already paid for returns its
// document and false.
func (s *Service) pay(ctx context.Context, doc *entity.CVDocument, cost int64, description string, also func(tx *gorm.DB) error) (*entity.CVDocument, bool, error) {
	db, userID, requestID, created := s.db.WithContext(ctx), doc.UserID, doc.RequestID, true
	// The AI's work is done: save it even if the app stops waiting now.
	err := s.db.WithContext(context.WithoutCancel(ctx)).Transaction(func(tx *gorm.DB) error {
		now := s.now()
		if err := expiry.SyncTx(tx, userID, now); err != nil {
			return err
		}
		var w entity.TokenWallet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&w).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return insufficient(0, cost)
			}
			return err
		}
		// Under the wallet lock: a concurrent request with this id may have won.
		if existing, err := s.byRequest(tx, userID, requestID); err != nil {
			return err
		} else if existing != nil {
			doc, created = existing, false
			return nil
		}
		if w.Balance < cost {
			return insufficient(w.Balance, cost)
		}
		occurred := now
		// Expiry sync picks up usage strictly after its cursor.
		if w.UsageSyncedAt != nil && !occurred.After(*w.UsageSyncedAt) {
			occurred = w.UsageSyncedAt.Add(time.Microsecond)
		}
		if err := tx.Model(&entity.TokenWallet{}).Where("id = ?", w.ID).
			Updates(map[string]any{"balance": w.Balance - cost, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Create(doc).Error; err != nil {
			return err
		}
		if also != nil {
			if err := also(tx); err != nil {
				return err
			}
		}
		ref := doc.ID
		if err := tx.Create(&entity.TokenLedger{
			OccurredAt: occurred, WalletID: w.ID, Direction: entity.DirectionOUT, Amount: cost,
			BalanceBefore: w.Balance, BalanceAfter: w.Balance - cost, SourceType: entity.SourceTypeUsage,
			ReferenceID: &ref, Description: description,
			Metadata:  entity.TokenLedgerMetadata{"feature": feature, "cv_document_id": doc.ID.String(), "language": doc.Language},
			CreatedAt: now,
		}).Error; err != nil {
			return err
		}
		return tx.Model(&entity.Persona{}).Where("user_id = ?", userID).Update("cv_created", true).Error
	})
	var f Failure
	if errors.As(err, &f) {
		return nil, false, f
	}
	if err != nil {
		// The unique index catches a duplicate the lock did not serialize.
		if existing, findErr := s.byRequest(db, userID, requestID); findErr == nil && existing != nil {
			return existing, false, nil
		}
		return nil, false, dbFailure(err)
	}
	return doc, created, nil
}

func (s *Service) newDocument(db *gorm.DB, userID uuid.UUID, req CreateRequest, activities []entity.PortfolioActivity, draft AIDraftResponse) (*entity.CVDocument, error) {
	var user entity.User
	if err := db.Where("id = ?", userID).First(&user).Error; err != nil {
		return nil, err
	}
	var links []entity.UserLink
	if err := db.Where("user_id = ?", userID).Order("position").Limit(maxLinks).Find(&links).Error; err != nil {
		return nil, err
	}
	c := entity.CVContent{
		Contact:   entity.CVContact{Name: user.Fullname, Email: user.Email, Phone: user.PhoneNumber, City: req.City},
		Summary:   entity.CVSummary{Suggestion: draft.Summary, Text: draft.Summary},
		Education: req.Education,
		Skills:    req.Skills,
		Languages: req.Languages,
	}
	for _, l := range links {
		label := linkLabels[l.Platform]
		if l.Platform == "portfolio" && req.Language == "en" {
			label = "Portfolio"
		}
		if l.Platform == "other" && req.Language == "en" {
			label = "Website"
		}
		c.Links = append(c.Links, entity.CVLink{Platform: l.Platform, Label: label, URL: l.URL})
	}
	byID := map[string]AIDraftItem{}
	for _, it := range draft.Items {
		byID[it.ID] = it
	}
	for _, a := range activities {
		ai := byID[a.ID.String()]
		it := newItem(a)
		it.Suggestion, it.Relevant = ai.Bullets, ai.Relevant
		if len(ai.Bullets) > 0 {
			it.Bullets = append([]string(nil), ai.Bullets...)
		}
		c.Items = append(c.Items, it)
	}
	for _, q := range draft.Questions {
		c.Questions = append(c.Questions, entity.CVQuestion{ActivityID: q.ID, Question: q.Question})
	}
	normalize(&c)
	return &entity.CVDocument{
		ID: uuid.New(), UserID: userID, RequestID: req.RequestID, Title: req.TargetPosition,
		Language: req.Language, TargetPosition: req.TargetPosition, Content: c,
	}, nil
}

// newItem is an activity in the user's own words.
func newItem(a entity.PortfolioActivity) entity.CVItem {
	title := a.Role
	if title == "" {
		title = a.Name
	}
	return entity.CVItem{
		ActivityID: a.ID.String(), Category: a.Category, Section: sectionOf(a.Category),
		Title: title, Name: a.Name, Organization: a.Organization, Location: a.Location,
		Start: a.StartDate.Format("2006-01"), End: monthOf(a.EndDate), ProofLink: a.ProofLink,
		Original: originalText(a), Bullets: originalBullets(a), Included: true,
	}
}

func originalText(a entity.PortfolioActivity) string {
	return strings.TrimSpace(a.Activities + "\n" + a.Outcomes)
}

// normalize turns nil lists into empty ones so the app always gets arrays.
func normalize(c *entity.CVContent) {
	nz := func(v []string) []string {
		if v == nil {
			return []string{}
		}
		return v
	}
	if c.Links == nil {
		c.Links = []entity.CVLink{}
	}
	if c.Education == nil {
		c.Education = []entity.CVEducation{}
	}
	if c.Items == nil {
		c.Items = []entity.CVItem{}
	}
	if c.Languages == nil {
		c.Languages = []entity.CVSpokenLanguage{}
	}
	if c.Questions == nil {
		c.Questions = []entity.CVQuestion{}
	}
	c.Skills.Hard, c.Skills.Tools, c.Skills.Soft = nz(c.Skills.Hard), nz(c.Skills.Tools), nz(c.Skills.Soft)
	for i := range c.Items {
		c.Items[i].Suggestion = nz(c.Items[i].Suggestion)
		c.Items[i].Bullets = nz(c.Items[i].Bullets)
	}
}

func (s *Service) List(ctx context.Context, userID uuid.UUID) ([]Summary, error) {
	out := []Summary{}
	err := s.db.WithContext(ctx).Model(&entity.CVDocument{}).
		Select("id, title, language, target_position, created_at, updated_at, job IS NOT NULL AS for_job, COALESCE(job->>'company', '') AS company").
		Where("user_id = ?", userID).Order("updated_at DESC").Scan(&out).Error
	if err != nil {
		return nil, dbFailure(err)
	}
	return out, nil
}

func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (*entity.CVDocument, error) {
	var doc entity.CVDocument
	err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, notFound()
	}
	if err != nil {
		return nil, dbFailure(err)
	}
	normalize(&doc.Content)
	return &doc, nil
}

func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, req UpdateRequest) (*entity.CVDocument, error) {
	doc, err := s.Get(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" || tooLong(title, 150) {
		return nil, invalid("judul wajib diisi (maksimal 150 karakter)")
	}
	allowed := map[string]bool{}
	for _, it := range doc.Content.Items {
		allowed[it.ActivityID] = true
	}
	c := req.Content
	if err := validateContent(&c, allowed); err != nil {
		return nil, err
	}
	normalize(&c)
	doc.Title, doc.Content = title, c
	if err := s.db.WithContext(ctx).Model(&entity.CVDocument{}).Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{"title": title, "content": c, "updated_at": s.now()}).Error; err != nil {
		return nil, dbFailure(err)
	}
	return s.Get(ctx, userID, id)
}

func validateContent(c *entity.CVContent, allowed map[string]bool) error {
	ct := c.Contact
	if tooLong(ct.Name, 100) || tooLong(ct.Email, 150) || tooLong(ct.Phone, 30) || tooLong(ct.City, 100) {
		return invalid("kontak terlalu panjang")
	}
	if len(c.Links) > maxLinks {
		return invalid("tautan maksimal %d", maxLinks)
	}
	for i, l := range c.Links {
		u, err := weblink.Normalize(l.URL)
		if err != nil || u == "" || tooLong(l.Platform, 20) || tooLong(l.Label, 40) {
			return invalid("tautan %d", i+1)
		}
		c.Links[i].URL = u
	}
	if tooLong(c.Summary.Text, 1200) || tooLong(c.Summary.Suggestion, 1200) {
		return invalid("ringkasan maksimal 1200 karakter")
	}
	if err := checkEducation(c.Education); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, it := range c.Items {
		if !allowed[it.ActivityID] || seen[it.ActivityID] {
			return invalid("kegiatan tidak dikenal")
		}
		seen[it.ActivityID] = true
		if _, ok := map[string]bool{"experience": true, "project": true, "organization": true, "certification": true}[it.Section]; !ok {
			return invalid("bagian kegiatan")
		}
		if tooLong(it.Title, 150) || tooLong(it.Name, 200) || tooLong(it.Organization, 150) || tooLong(it.Location, 100) ||
			tooLong(it.ProofLink, weblink.MaxLength) || tooLong(it.Original, 6100) || len(it.Suggestion) > maxBullets {
			return invalid("kegiatan terlalu panjang")
		}
		if len(it.Bullets) > maxBullets {
			return invalid("poin maksimal %d per kegiatan", maxBullets)
		}
		for _, b := range it.Bullets {
			if tooLong(b, 300) {
				return invalid("poin maksimal 300 karakter")
			}
		}
		if err := checkMonth("kegiatan.start", it.Start, true); err != nil {
			return err
		}
		if err := checkMonth("kegiatan.end", it.End, false); err != nil {
			return err
		}
	}
	if err := checkSkills(c.Skills, c.Languages); err != nil {
		return err
	}
	if len(c.Questions) > 10 {
		return invalid("pertanyaan maksimal 10")
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	res := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&entity.CVDocument{})
	if res.Error != nil {
		return dbFailure(res.Error)
	}
	if res.RowsAffected == 0 {
		return notFound()
	}
	return nil
}
