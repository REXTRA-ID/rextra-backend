package cv

import (
	"context"
	"errors"
	"testing"
	"time"

	"rextra-backend/internal/entity"
)

// countingAI counts every call and answers with an error.
type countingAI struct{ calls int }

func (c *countingAI) no() error { c.calls++; return errors.New("called") }

func (c *countingAI) Draft(context.Context, AIDraftRequest) (AIDraftResponse, error) {
	return AIDraftResponse{}, c.no()
}
func (c *countingAI) Score(context.Context, AIScoreRequest) (AIScoreResponse, error) {
	return AIScoreResponse{}, c.no()
}
func (c *countingAI) ReviewActivity(context.Context, AIActivityReviewRequest) (AIScoreResponse, error) {
	return AIScoreResponse{}, c.no()
}
func (c *countingAI) ReadJob(context.Context, AIJobRequest) (AIJobResponse, error) {
	return AIJobResponse{}, c.no()
}
func (c *countingAI) Tailor(context.Context, AITailorRequest) (AITailorResponse, error) {
	return AITailorResponse{}, c.no()
}

// No feature that calls the AI may run, use a quota or cost a token for a user
// who is under 18, whose age is unknown or who has not agreed to the use of AI.
func TestAIFeaturesNeedAgeAndConsent(t *testing.T) {
	_, _, f, docID, checkID := tailorSetup(t, 20)
	db, ai, ctx := f.db, &countingAI{}, context.Background()
	s := NewService(db, ai)
	var act entity.PortfolioActivity
	must(t, db.Where("user_id = ?", f.user).First(&act).Error)
	var start entity.CVDocument
	must(t, db.First(&start, "id = ?", docID).Error)
	before := balance(t, db, f.user)

	minor := time.Now().AddDate(-17, 0, 0)
	for code, values := range map[string]map[string]any{
		"birth_date_required": {"birth_date": nil, "ai_consent_at": adult},
		"age_restricted":      {"birth_date": minor, "ai_consent_at": adult},
		"consent_required":    {"birth_date": adult, "ai_consent_at": nil},
	} {
		must(t, db.Model(&entity.User{}).Where("id = ?", f.user).Updates(values).Error)
		for name, run := range map[string]func() error{
			"draft":    func() error { _, _, err := s.Create(ctx, f.user, createReq()); return err },
			"review":   func() error { _, err := s.Review(ctx, f.user, docID); return err },
			"activity": func() error { _, err := s.ReviewActivity(ctx, f.user, act.ID); return err },
			"job": func() error {
				_, err := s.CheckJob(ctx, f.user, docID, jobReq())
				return err
			},
			"tailor": func() error {
				_, _, err := s.TailorJob(ctx, f.user, docID, checkID, tailorReq())
				return err
			},
		} {
			failure, ok := run().(Failure)
			if !ok || failure.Code != code || failure.Status != 403 {
				t.Errorf("%s, %s: %+v", code, name, failure)
			}
		}
		// What needs no AI stays open, and so do results made before consent was withdrawn.
		if _, err := s.Get(ctx, f.user, docID); err != nil {
			t.Errorf("%s: draft: %v", code, err)
		}
		if _, err := s.JobFit(ctx, f.user, docID, checkID, 0); err != nil {
			t.Errorf("%s: job fit: %v", code, err)
		}
		if _, err := s.Quality(ctx, f.user, docID); err != nil {
			t.Errorf("%s: quality: %v", code, err)
		}
		if _, err := s.ActivityQuality(ctx, f.user, act.ID); err != nil {
			t.Errorf("%s: activity quality: %v", code, err)
		}
	}
	if now := balance(t, db, f.user); ai.calls != 0 || now != before {
		t.Errorf("%d calls, balance %d -> %d", ai.calls, before, now)
	}
	var after entity.CVDocument
	must(t, db.First(&after, "id = ?", docID).Error)
	if after.ReviewsUsed != start.ReviewsUsed || after.JobChecksUsed != start.JobChecksUsed {
		t.Errorf("quota used: %d reviews, %d checks", after.ReviewsUsed, after.JobChecksUsed)
	}
}
