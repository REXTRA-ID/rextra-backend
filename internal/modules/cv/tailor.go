package cv

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// TailorCost is the price of a CV version for one job ad, including 3 AI
	// reviews (decided 29-12-2026).
	TailorCost int64 = 4

	TailorReady      = "ready"
	TailorNoEvidence = "no_evidence"
	TailorIsVersion  = "version"

	// minKept activities stay in the CV however few of them fit the job.
	minKept  = 3
	maxTerms = 10
)

type TailorRequest struct {
	RequestID string `json:"request_id"`
	Position  int    `json:"position"`
	// TargetPosition is printed on the CV; empty takes the title in the ad.
	TargetPosition string `json:"target_position"`
}

// evidence is the CV's items with their current Portofolio text, plus the
// activities added later that show something the job asks for, and the skills
// and tools of the job that the user's own data shows. doc is not changed.
func evidence(doc *entity.CVDocument, activities []entity.PortfolioActivity, wanted []entity.CVJobRequirement) ([]entity.CVItem, []AITailorRequirement) {
	items := make([]entity.CVItem, 0, len(doc.Content.Items))
	inDraft := map[string]int{}
	for _, it := range doc.Content.Items {
		it.Bullets = slices.Clone(it.Bullets)
		it.Suggestion = slices.Clone(it.Suggestion)
		inDraft[it.ActivityID] = len(items)
		items = append(items, it)
	}
	var later []entity.CVItem
	for _, a := range activities {
		if i, ok := inDraft[a.ID.String()]; ok {
			items[i].Original = originalText(a)
		} else {
			later = append(later, newItem(a))
		}
	}

	var skills []entity.CVJobRequirement
	for _, r := range wanted {
		if r.Kind == "skill" || r.Kind == "tool" {
			skills = append(skills, r)
		}
	}
	shows := func(it entity.CVItem, r entity.CVJobRequirement) bool {
		text := strings.Join(append([]string{it.Title, it.Name, it.Original}, it.Bullets...), "\n")
		return mentionsAny(text, append([]string{r.Label}, r.Terms...))
	}
	for _, it := range later {
		if len(items) >= maxActivities || !slices.ContainsFunc(skills, func(r entity.CVJobRequirement) bool { return shows(it, r) }) {
			continue
		}
		// Newest first, like the rest.
		at := slices.IndexFunc(items, func(o entity.CVItem) bool { return o.Start < it.Start })
		if at < 0 {
			at = len(items)
		}
		it.Included = false // until it is used
		items = slices.Insert(items, at, it)
	}

	c := &doc.Content
	listed := strings.Join(slices.Concat([]string{c.Summary.Text}, c.Skills.Hard, c.Skills.Tools, c.Skills.Soft), "\n")
	var out []AITailorRequirement
	for _, r := range skills {
		req := AITailorRequirement{Label: r.Label, Terms: []string{}, ItemIDs: []string{}}
		for _, it := range items {
			if shows(it, r) {
				req.ItemIDs = append(req.ItemIDs, it.ActivityID)
			}
		}
		names := append([]string{r.Label}, r.Terms...)
		if len(req.ItemIDs) == 0 && !mentionsAny(listed, names) {
			continue
		}
		// The AI service compares names literally, so it gets our synonyms too.
		terms := slices.Clone(r.Terms)
		for _, n := range names {
			terms = append(terms, termGroups[termKey(n)]...)
		}
		for _, t := range terms {
			if len(req.Terms) < maxTerms && !slices.Contains(req.Terms, t) {
				req.Terms = append(req.Terms, t)
			}
		}
		out = append(out, req)
	}
	return items, out
}

// proven says whether any activity shows something the job asks for. A name
// in the skill list alone gives nothing to write about.
func proven(reqs []AITailorRequirement) bool {
	return slices.ContainsFunc(reqs, func(r AITailorRequirement) bool { return len(r.ItemIDs) > 0 })
}

// applyTailored puts the AI's answer into items and summary. It returns nil
// when nothing would change. known are the activities the CV already had.
func applyTailored(c *entity.CVContent, known map[string]bool, reqs []AITailorRequirement, answer AITailorResponse, oldTarget, newTarget string) *entity.CVJob {
	job := &entity.CVJob{Changes: []entity.CVJobChange{}, TurnedOff: []entity.CVJobItem{}, TurnedOn: []entity.CVJobItem{}, Rejected: answer.Rejected}

	was := map[string]bool{}
	for _, it := range c.Items {
		was[it.ActivityID] = it.Included
	}
	proof, needed := map[string]bool{}, map[string]bool{}
	for _, r := range reqs {
		for _, id := range r.ItemIDs {
			proof[id] = true
		}
		if len(r.ItemIDs) > 0 && !slices.ContainsFunc(r.ItemIDs, func(id string) bool { return was[id] || needed[id] }) {
			needed[r.ItemIDs[0]] = true // nothing in the CV shows it yet
		}
	}
	before, kept := 0, 0
	for i := range c.Items {
		it := &c.Items[i]
		fits := slices.Contains(answer.Relevant, it.ActivityID)
		if len(answer.Relevant) == 0 {
			fits = it.Relevant // no opinion: keep the user's selection
		}
		if it.Included {
			before++
		}
		switch {
		case it.Included:
			it.Included = fits || proof[it.ActivityID] || len(answer.Relevant) == 0
		case known[it.ActivityID]:
			// The user switched it off: it only returns when nothing else shows a skill.
			it.Included = needed[it.ActivityID]
		default:
			it.Included = needed[it.ActivityID] || fits
		}
		it.Relevant = fits || proof[it.ActivityID]
		if it.Included {
			kept++
		}
	}
	for i := range c.Items {
		if it := &c.Items[i]; kept < min(minKept, before) && was[it.ActivityID] && !it.Included {
			it.Included = true
			kept++
		}
	}

	for i := range c.Items {
		it := &c.Items[i]
		ref := entity.CVJobItem{ActivityID: it.ActivityID, Title: it.Title}
		if was[it.ActivityID] && !it.Included {
			job.TurnedOff = append(job.TurnedOff, ref)
		}
		if !was[it.ActivityID] && it.Included {
			job.TurnedOn = append(job.TurnedOn, ref)
		}
		if !it.Included {
			continue
		}
		added := ""
		for _, b := range answer.Bullets {
			text := strings.TrimSpace(b.Text)
			if b.ID != it.ActivityID || text == "" || tooLong(text, 300) || slices.Contains(it.Bullets, text) {
				continue
			}
			change := entity.CVJobChange{ActivityID: it.ActivityID, Title: it.Title, After: text}
			switch {
			case b.Index == nil && added == "" && len(it.Bullets) < maxBullets:
				added = text
			case b.Index != nil && *b.Index >= 0 && *b.Index < len(it.Bullets):
				change.Before = it.Bullets[*b.Index]
				it.Bullets[*b.Index] = text
			default:
				continue
			}
			job.Changes = append(job.Changes, change)
		}
		if added != "" {
			// First: a full page prints only the first two bullets.
			it.Bullets = slices.Insert(it.Bullets, 0, added)
		}
		it.Suggestion = slices.Clone(it.Bullets)
	}

	old := strings.TrimSpace(c.Summary.Text)
	next := strings.TrimSpace(answer.Summary)
	if next == "" || tooLong(next, 1200) {
		next = old
	}
	if next == old && len(job.Changes)+len(job.TurnedOff)+len(job.TurnedOn) == 0 {
		return nil
	}
	// The user's own summary must not name another position than the header.
	if next == old && oldTarget != "" && !mentions(old, newTarget) {
		next = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(oldTarget)).ReplaceAllLiteralString(old, newTarget)
		if tooLong(next, 1200) {
			next = old
		}
	}
	if next != old {
		job.Changes = slices.Insert(job.Changes, 0, entity.CVJobChange{ActivityID: "summary", Title: "Ringkasan", Before: old, After: next})
	}
	c.Summary = entity.CVSummary{Suggestion: next, Text: next}
	return job
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}

// TailorJob makes a version of the CV for one job ad and charges TailorCost.
// The CV itself is not changed. Nothing is charged when the AI fails or finds
// nothing to change; a repeated request_id returns the first version.
func (s *Service) TailorJob(ctx context.Context, userID, docID, checkID uuid.UUID, req TailorRequest) (*entity.CVDocument, bool, error) {
	if _, err := uuid.Parse(req.RequestID); err != nil {
		return nil, false, invalid("request_id")
	}
	req.TargetPosition = strings.TrimSpace(strings.ReplaceAll(req.TargetPosition, "\x00", ""))
	if tooLong(req.TargetPosition, 150) {
		return nil, false, invalid("posisi maksimal 150 karakter")
	}
	db := s.db.WithContext(ctx)
	if doc, err := s.byRequest(db, userID, req.RequestID); err != nil {
		return nil, false, dbFailure(err)
	} else if doc != nil {
		return doc, false, nil
	}
	doc, check, activities, err := s.loadJob(ctx, userID, docID, checkID, req.Position)
	if err != nil {
		return nil, false, err
	}
	if err := s.adultOnly(ctx, userID); err != nil {
		return nil, false, err
	}
	if doc.Job != nil && doc.Job.CheckID == checkID {
		return nil, false, Failure{Status: http.StatusConflict, Code: "already_version", Message: "CV ini sudah dibuat untuk lowongan itu."}
	}
	position := check.Positions[req.Position]
	target := req.TargetPosition
	if target == "" {
		target = cut(strings.TrimSpace(position.Title), 150)
	}
	if target == "" {
		target = doc.TargetPosition
	}
	c := doc.Content
	items, reqs := evidence(doc, activities, position.Requirements)
	if !proven(reqs) {
		return nil, false, Failure{Status: http.StatusUnprocessableEntity, Code: "no_evidence",
			Message: "Belum ada kegiatanmu yang menunjukkan skill di lowongan ini, jadi versi khusus belum bisa dibuat. Token tidak terpotong."}
	}
	if s.tailor == nil {
		return nil, false, Failure{Status: http.StatusServiceUnavailable, Code: "cv_unavailable", Message: "Versi CV per lowongan belum tersedia."}
	}
	var wallet entity.TokenWallet
	if err := db.Where("user_id = ?", userID).First(&wallet).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, dbFailure(err)
	}
	if wallet.Balance < TailorCost {
		return nil, false, insufficient(wallet.Balance, TailorCost)
	}

	known := map[string]bool{}
	for _, it := range c.Items {
		known[it.ActivityID] = true
	}
	c.Items = items
	aiReq := AITailorRequest{Language: doc.Language, TargetPosition: target, Education: aiEducation(c.Education),
		Summary: c.Summary.Text, Skills: slices.Concat([]string{}, c.Skills.Hard, c.Skills.Tools, c.Skills.Soft), Requirements: reqs}
	for _, it := range items {
		aiReq.Items = append(aiReq.Items, AIScoreItem{ID: it.ActivityID, Section: it.Section, Title: it.Title, Name: it.Name,
			Organization: it.Organization, Original: it.Original, Bullets: it.Bullets})
	}
	answer, err := s.tailor.Tailor(ctx, aiReq)
	if err != nil {
		return nil, false, Failure{Status: http.StatusServiceUnavailable, Code: "cv_ai_unavailable",
			Message: "Versi CV belum bisa dibuat. Token tidak terpotong. Coba lagi sebentar."}
	}
	job := applyTailored(&c, known, reqs, answer, doc.TargetPosition, target)
	if job == nil {
		return nil, false, Failure{Status: http.StatusUnprocessableEntity, Code: "no_changes",
			Message: "AI tidak menemukan perubahan yang aman untuk lowongan ini, jadi CV-mu bisa dipakai apa adanya. Token tidak terpotong."}
	}
	job.CheckID, job.SourceCheckID, job.SourcePosition, job.Company = uuid.New(), check.ID, req.Position, check.Company
	c.Questions = nil
	normalize(&c)
	title := target
	if check.Company != "" {
		title += " · " + check.Company
	}
	version := &entity.CVDocument{ID: uuid.New(), UserID: userID, RequestID: req.RequestID, Title: cut(title, 150),
		Language: doc.Language, TargetPosition: target, Content: c, Job: job}
	return s.pay(ctx, version, TailorCost, "CV Generator — versi CV untuk lowongan", func(tx *gorm.DB) error {
		// Its own copy, so the version survives when the source CV is deleted.
		return tx.Omit("Document").Create(&entity.CVJobCheck{ID: job.CheckID, UserID: userID, RequestID: uuid.NewString(),
			CVDocumentID: version.ID, Company: check.Company, Language: check.Language, AdText: check.AdText,
			Positions: entity.CVJobPositions{position}, CreatedAt: s.now()}).Error
	})
}

// jobSkills are the skills and tools asked for by the ad a version was made for.
func (s *Service) jobSkills(ctx context.Context, doc *entity.CVDocument) ([]entity.CVJobRequirement, error) {
	var check entity.CVJobCheck
	err := s.db.WithContext(ctx).Where("id = ? AND cv_document_id = ?", doc.Job.CheckID, doc.ID).First(&check).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && len(check.Positions) == 0) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []entity.CVJobRequirement
	for _, r := range check.Positions[0].Requirements {
		if r.Kind == "skill" || r.Kind == "tool" {
			out = append(out, r)
		}
	}
	return out, nil
}
