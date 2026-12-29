package cv

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
)

func goodActivity() entity.PortfolioActivity {
	end := time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)
	a := entity.PortfolioActivity{Name: "Magang Analis", Category: "Magang", Role: "Intern", IsFinished: true,
		StartDate: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), EndDate: &end, Organization: "PT Rahasia",
		Activities: "Menyusun dashboard penjualan dengan Looker Studio.", Outcomes: "Dashboard dipakai 3 tim setiap minggu."}
	a.Review = &entity.CVReview{Known: []string{textKey(a.Activities), textKey(a.Outcomes)}}
	return a
}

func TestCheckActivity(t *testing.T) {
	now := time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC)
	soon := now.AddDate(0, 1, 0)
	for name, tc := range map[string]struct {
		change func(*entity.PortfolioActivity)
		key    string
		want   string
	}{
		"good actions":                    {func(*entity.PortfolioActivity) {}, "activities", StatusGood},
		"good result":                     {func(*entity.PortfolioActivity) {}, "outcomes", StatusGood},
		"good proof":                      {func(*entity.PortfolioActivity) {}, "proof", StatusGood},
		"no actions":                      {func(a *entity.PortfolioActivity) { a.Activities = " " }, "activities", StatusImprove},
		"too short":                       {func(a *entity.PortfolioActivity) { a.Activities = "Membantu tim" }, "activities", StatusImprove},
		"a duty":                          {func(a *entity.PortfolioActivity) { a.Activities = "Bertanggung jawab atas data penjualan toko" }, "activities", StatusImprove},
		"not reviewed yet":                {func(a *entity.PortfolioActivity) { a.Review = nil }, "activities", StatusUnchecked},
		"no result, finished":             {func(a *entity.PortfolioActivity) { a.Outcomes = "" }, "outcomes", StatusImprove},
		"no result, still running":        {func(a *entity.PortfolioActivity) { a.Outcomes, a.IsFinished = "", false }, "outcomes", StatusUnchecked},
		"no result, ends later":           {func(a *entity.PortfolioActivity) { a.Outcomes, a.EndDate = "", &soon }, "outcomes", StatusUnchecked},
		"internship without organization": {func(a *entity.PortfolioActivity) { a.Organization = "" }, "proof", StatusImprove},
		"project without link":            {func(a *entity.PortfolioActivity) { a.Category = "Proyek" }, "proof", StatusImprove},
		"project with link": {func(a *entity.PortfolioActivity) {
			a.Category, a.Organization, a.ProofLink = "Proyek", "", "https://github.com/x"
		}, "proof", StatusGood},
	} {
		a := goodActivity()
		tc.change(&a)
		r := CheckActivity(&a, now)
		c := criterion(t, r, tc.key)
		if c.Status != tc.want || (c.Status == StatusImprove) != (len(c.Issues) > 0) || c.Why == "" || c.Analysis == "" {
			t.Errorf("%s: %+v", name, c)
		}
		if len(r.Criteria) != 3 || r.ReviewLimit != 2 {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestActivityFindingFollowsItsText(t *testing.T) {
	a := goodActivity()
	a.Review.Findings = []entity.CVFinding{{ActivityID: "activities", Before: a.Activities, Issue: "Belum jelas.", Suggestion: "Menyusun dashboard penjualan."}}
	c := criterion(t, CheckActivity(&a, time.Now()), "activities")
	if c.Status != StatusImprove || c.Issues[0].ActivityID != "activities" || c.Issues[0].Before != a.Activities || c.Issues[0].Suggestion == "" {
		t.Fatalf("%+v", c)
	}
	a.Activities = "Teks lain yang belum pernah dinilai"
	if c := criterion(t, CheckActivity(&a, time.Now()), "activities"); c.Status != StatusUnchecked {
		t.Fatalf("%+v", c)
	}
}

func TestReviewActivityIsLimitedFreeAndOpenToAll(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 1, 5)
	must(t, db.Exec("UPDATE personas SET persona_type = 'pathfinder' WHERE user_id = ?", f.user).Error)
	var a entity.PortfolioActivity
	must(t, db.Where("user_id = ?", f.user).First(&a).Error)
	must(t, db.Model(&a).Updates(map[string]any{"organization": "PT Rahasia", "location": "Bandung", "proof_link": "https://github.com/x"}).Error)
	ai := &fakeScorer{scoreErr: errors.New("down")}
	svc := NewService(db, ai)
	ctx := context.Background()
	if _, err := svc.ReviewActivity(ctx, f.user, a.ID); failureOf(err).Status != http.StatusServiceUnavailable {
		t.Fatalf("err = %v", err)
	}
	r, err := svc.ActivityQuality(ctx, f.user, a.ID)
	must(t, err)
	if r.ReviewsLeft != 2 {
		t.Fatalf("a failure must not use a review: %+v", r)
	}
	ai.scoreErr = nil
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.ReviewActivity(ctx, f.user, a.ID); err != nil && failureOf(err).Code != "review_limit" {
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	if ai.scores != 3 { // one failure, two reviews
		t.Fatalf("calls = %d", ai.scores)
	}
	r, err = svc.ActivityQuality(ctx, f.user, a.ID)
	must(t, err)
	if c := criterion(t, r, "activities"); r.ReviewsLeft != 0 || c.Issues[len(c.Issues)-1].Suggestion == "" {
		t.Fatalf("%+v", r)
	}
	if balance(t, db, f.user) != 5 {
		t.Fatal("reviewing an activity is free")
	}
	sent, _ := json.Marshal(ai.lastActivity)
	for _, private := range []string{"PT Rahasia", "Bandung", "github.com"} {
		if strings.Contains(string(sent), private) {
			t.Errorf("sent %q to the AI", private)
		}
	}
}

func TestReviewActivityNeedsText(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 1, 5)
	var a entity.PortfolioActivity
	must(t, db.Where("user_id = ?", f.user).First(&a).Error)
	must(t, db.Model(&a).Updates(map[string]any{"activities": "", "outcomes": " "}).Error)
	ai := &fakeScorer{}
	if _, err := NewService(db, ai).ReviewActivity(context.Background(), f.user, a.ID); failureOf(err).Code != "nothing_to_review" || ai.scores != 0 {
		t.Fatalf("err = %v", err)
	}
}

func TestActivityQualityHTTP(t *testing.T) {
	db := testDB(t)
	f := newAchiever(t, db, 1, 5)
	var a entity.PortfolioActivity
	must(t, db.Where("user_id = ?", f.user).First(&a).Error)
	path := "/api/v1/portfolio/activities/" + a.ID.String() + "/quality"
	app := router(NewService(db, &fakeScorer{}), f.user)
	rec, body := call(app, http.MethodGet, path, nil)
	if data, _ := body["data"].(map[string]any); rec.Code != http.StatusOK || len(data["criteria"].([]any)) != 3 || data["reviews_left"].(float64) != 2 {
		t.Fatalf("get = %d %v", rec.Code, body)
	}
	if rec, body := call(app, http.MethodPost, path, nil); rec.Code != http.StatusOK || body["data"].(map[string]any)["reviews_left"].(float64) != 1 {
		t.Fatalf("post = %d %v", rec.Code, body)
	}
	other := router(NewService(db, &fakeScorer{}), uuid.New())
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if rec, _ := call(other, m, path, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s by another user = %d", m, rec.Code)
		}
	}
}
