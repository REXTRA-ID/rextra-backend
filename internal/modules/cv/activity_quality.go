package cv

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// MaxActivityReviews is how many free AI reviews one activity has
	// (decided 29-12-2026).
	MaxActivityReviews = 2

	// Fewer words than this cannot name an action and what it was about.
	minActionWords = 4
)

// CheckActivity judges one Portofolio activity by the RFS: does it name the
// action, the result with its impact, and something a recruiter can verify.
func CheckActivity(a *entity.PortfolioActivity, now time.Time) Report {
	return newReport(a.Review, a.ReviewsUsed, MaxActivityReviews,
		checkActions(a), checkOutcomes(a, now), checkActivityProof(a))
}

// aiVerdict adds what the AI said about text, or leaves the criterion
// unchecked when it has not seen this text.
func (c *Criterion) aiVerdict(review *entity.CVReview, field, text, good string) {
	known := false
	if review != nil {
		for _, f := range review.Findings {
			if f.ActivityID == field && strings.TrimSpace(f.Before) == strings.TrimSpace(text) {
				// The AI's finding covers what the simple checks saw.
				c.Issues = []Issue{{Text: f.Issue, ActivityID: field, Before: f.Before, Suggestion: f.Suggestion}}
			}
		}
		for _, key := range review.Known {
			known = known || key == textKey(text)
		}
	}
	c.settle(good, "Kalimatnya masih bisa diperkuat.")
	if c.Status == StatusGood && !known {
		c.uncheck("Sudah terisi. Kalimatnya belum dinilai AI.")
	}
}

func checkActions(a *entity.PortfolioActivity) Criterion {
	cr := Criterion{Key: "activities", Title: "Aksi yang kamu lakukan",
		Why: "HRD ingin tahu apa yang kamu kerjakan sendiri. Kata kerja yang jelas, misalnya \"Menyusun\" atau \"Menganalisis\", membuat peranmu mudah dipahami."}
	text := strings.TrimSpace(a.Activities)
	if text == "" {
		cr.add("Aktivitas masih kosong. Tulis apa yang kamu kerjakan dan caranya.")
		cr.settle("", "Belum diisi.")
		return cr
	}
	if weakStart.MatchString(text) {
		cr.add("Awali dengan kata kerja yang menunjukkan aksimu, misalnya \"Menyusun\" atau \"Menganalisis\".")
	} else if len(strings.Fields(text)) < minActionWords {
		cr.add("Terlalu singkat. Tambahkan apa yang kamu kerjakan dan alat atau cara yang kamu pakai.")
	}
	cr.aiVerdict(a.Review, "activities", text, "Aksimu jelas.")
	return cr
}

func checkOutcomes(a *entity.PortfolioActivity, now time.Time) Criterion {
	cr := Criterion{Key: "outcomes", Title: "Hasil dan dampak",
		Why: "Hasil membedakan kamu dari orang lain dengan peran yang sama. Angka membantu, tetapi tulis hanya yang benar-benar terjadi."}
	text := strings.TrimSpace(a.Outcomes)
	if text == "" {
		if !a.IsFinished || (a.EndDate != nil && a.EndDate.After(now)) {
			cr.uncheck("Kegiatan masih berjalan. Isi luarannya setelah ada hasil.")
			return cr
		}
		cr.add("Luaran masih kosong. Tulis hasilnya, siapa yang memakainya, atau apa yang berubah.")
		cr.settle("", "Belum diisi.")
		return cr
	}
	cr.aiVerdict(a.Review, "outcomes", text, "Hasilnya jelas.")
	return cr
}

func checkActivityProof(a *entity.PortfolioActivity) Criterion {
	cr := Criterion{Key: "proof", Title: "Bisa dicek HRD",
		Why: "HRD memeriksa klaim di CV lewat nama organisasi atau tautan bukti, misalnya sertifikat atau hasil proyek."}
	switch sectionOf(a.Category) {
	case "experience", "organization":
		if strings.TrimSpace(a.Organization) == "" {
			cr.add("Nama organisasi atau perusahaan belum diisi.")
		}
	default:
		if strings.TrimSpace(a.ProofLink) == "" {
			cr.add("Tautan bukti belum diisi. Tambahkan tautan sertifikat, hasil proyek, atau pengumuman lomba jika ada.")
		}
	}
	cr.settle("Ada keterangan yang bisa dicek.", "Belum ada keterangan yang bisa dicek.")
	return cr
}

func (s *Service) activity(ctx context.Context, userID, id uuid.UUID) (*entity.PortfolioActivity, error) {
	var a entity.PortfolioActivity
	err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).First(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Failure{Status: http.StatusNotFound, Code: "not_found", Message: "Kegiatan tidak ditemukan."}
	}
	if err != nil {
		return nil, dbFailure(err)
	}
	return &a, nil
}

// ActivityQuality is the current report of an activity; it costs nothing.
func (s *Service) ActivityQuality(ctx context.Context, userID, id uuid.UUID) (Report, error) {
	a, err := s.activity(ctx, userID, id)
	if err != nil {
		return Report{}, err
	}
	return CheckActivity(a, s.now()), nil
}

// ReviewActivity asks the AI to judge the two texts; a failed one is not counted.
func (s *Service) ReviewActivity(ctx context.Context, userID, id uuid.UUID) (Report, error) {
	a, err := s.activity(ctx, userID, id)
	if err != nil {
		return Report{}, err
	}
	if err := s.aiAllowed(ctx, userID); err != nil {
		return Report{}, err
	}
	if s.scorer == nil {
		return Report{}, Failure{Status: http.StatusServiceUnavailable, Code: "cv_unavailable", Message: "Penilaian AI belum tersedia."}
	}
	if strings.TrimSpace(a.Activities+a.Outcomes) == "" {
		return Report{}, Failure{Status: http.StatusUnprocessableEntity, Code: "nothing_to_review", Message: "Isi Aktivitas atau Luaran dulu."}
	}
	err = s.useReview(ctx, s.db.Model(&entity.PortfolioActivity{}).Where("id = ? AND user_id = ?", id, userID), MaxActivityReviews,
		Failure{Status: http.StatusConflict, Code: "review_limit",
			Message: fmt.Sprintf("Penilaian AI untuk kegiatan ini sudah dipakai %d kali.", MaxActivityReviews)},
		func(ctx context.Context) (*entity.CVReview, error) {
			answer, err := s.scorer.ReviewActivity(ctx, AIActivityReviewRequest{Name: a.Name, Category: a.Category, Role: a.Role,
				Ongoing: !a.IsFinished, Activities: a.Activities, Outcomes: a.Outcomes})
			if err != nil {
				return nil, Failure{Status: http.StatusServiceUnavailable, Code: "cv_ai_unavailable",
					Message: "Kegiatan belum bisa dinilai. Jatah penilaianmu tidak berkurang. Coba lagi sebentar."}
			}
			return s.newReview(answer, []string{textKey(a.Activities), textKey(a.Outcomes)}), nil
		})
	if err != nil {
		return Report{}, err
	}
	// Read again: the user may have edited the activity while the AI was working.
	return s.ActivityQuality(context.WithoutCancel(ctx), userID, id)
}
