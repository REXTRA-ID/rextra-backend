package cv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// MaxReviews is how many AI reviews one draft includes (decided 29-12-2026).
// The checks without AI are free and run on every read.
const MaxReviews = 3

const (
	StatusGood      = "good"
	StatusImprove   = "improve"
	StatusUnchecked = "unchecked"

	longBullet = 200
	// Half of the keywords or skills is enough for "good". A starting point,
	// to be calibrated with recruiters.
	enoughShare = 0.5
)

// Issue is one thing to improve. Before and Suggestion are set when the app
// can replace a text with one tap.
type Issue struct {
	Text       string `json:"text"`
	ActivityID string `json:"activity_id"` // empty when it is not about one activity; "summary" for the summary
	Title      string `json:"title"`
	Before     string `json:"before"`
	Suggestion string `json:"suggestion"`
}

type Criterion struct {
	Key      string  `json:"key"`
	Title    string  `json:"title"`
	Status   string  `json:"status"`
	Analysis string  `json:"analysis"`
	Why      string  `json:"why"`
	Issues   []Issue `json:"issues"`

	weight int
	share  float64 // 0..1, for the internal number only
}

// Report is the quality of a CV. It has no total number: the weights are not
// calibrated yet, so the number only stays in the database.
type Report struct {
	Criteria    []Criterion `json:"criteria"`
	Good        int         `json:"good"`
	Assessed    int         `json:"assessed"`
	ReviewsLeft int         `json:"reviews_left"`
	ReviewLimit int         `json:"review_limit"`
	ReviewedAt  *time.Time  `json:"reviewed_at"`
	Language    string      `json:"language"` // of the CV; empty for an activity
}

// Keywords are the hard skills and tools Kamus Karier lists for the position.
// Profession is empty when the position is not in Kamus Karier.
type Keywords struct {
	Profession string
	Names      []string
	// Job replaces Kamus Karier for a CV version made for one job ad: the
	// skills and tools that ad asks for.
	Job []entity.CVJobRequirement
}

var (
	nationalID    = regexp.MustCompile(`(?:^|\D)\d{16}(?:\D|$)`)
	privateData   = regexp.MustCompile(`(?i)\b(status pernikahan|berat badan|tinggi badan|tanggal lahir|marital status|date of birth)\b`)
	weakStart     = regexp.MustCompile(`(?i)^(bertanggung ?jawab|bertugas|tugas saya|saya|responsible for|in charge of|my|i)\b`)
	sentenceBreak = regexp.MustCompile(`[.!?]+(\s+|$)`)
	keywordParts  = regexp.MustCompile(`[/&(),]`)
)

// mentions says whether text names word as a whole word, ignoring case.
func mentions(text, word string) bool {
	text, word = strings.ToLower(text), strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return false
	}
	letter := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !letter(before) && !letter(after) {
			return true
		}
		from = start + 1
		for from < len(text) && !utf8.RuneStart(text[from]) {
			from++
		}
	}
}

func included(c *entity.CVContent) []entity.CVItem {
	var out []entity.CVItem
	for _, it := range c.Items {
		if it.Included {
			out = append(out, it)
		}
	}
	return out
}

func textKey(s string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(s)))
	return hex.EncodeToString(sum[:8])
}

// textKeys identifies every text the AI reviews: the summary and the bullets
// of included activities.
func textKeys(c *entity.CVContent) []string {
	keys := []string{textKey(c.Summary.Text)}
	for _, it := range included(c) {
		for _, b := range it.Bullets {
			keys = append(keys, textKey(b))
		}
	}
	return keys
}

// Check judges a CV by the rules of the plan. The writing criteria are only
// "good" when the AI has reviewed the texts as they are now.
func Check(doc *entity.CVDocument, layout Layout, k Keywords) Report {
	c := &doc.Content
	known := map[string]bool{}
	var findings []entity.CVFinding
	if doc.Review != nil {
		findings = doc.Review.Findings
		for _, key := range doc.Review.Known {
			known[key] = true
		}
	}
	r := newReport(doc.Review, doc.ReviewsUsed, MaxReviews,
		checkATS(c, layout), checkContact(c), checkSummary(c, findings, known),
		checkExperience(c, findings, known), checkKeywords(c, k), checkSkillProof(c), checkEducationQuality(c))
	r.Language = doc.Language
	return r
}

func newReport(review *entity.CVReview, used, limit int, criteria ...Criterion) Report {
	r := Report{ReviewsLeft: max(0, limit-used), ReviewLimit: limit, Criteria: criteria}
	if review != nil {
		at := review.At
		r.ReviewedAt = &at
	}
	for i := range r.Criteria {
		cr := &r.Criteria[i]
		if cr.Issues == nil {
			cr.Issues = []Issue{}
		}
		switch cr.Status {
		case StatusGood:
			r.Good++
			r.Assessed++
		case StatusImprove:
			r.Assessed++
		}
	}
	return r
}

// settle derives the status from the issues found.
func (c *Criterion) settle(good, improve string) {
	if len(c.Issues) == 0 {
		c.Status, c.Analysis, c.share = StatusGood, good, 1
		return
	}
	c.Status, c.Analysis = StatusImprove, improve
	c.share = max(0, 1-0.25*float64(len(c.Issues)))
}

func (c *Criterion) add(format string, args ...any) {
	c.Issues = append(c.Issues, Issue{Text: fmt.Sprintf(format, args...)})
}

func unprintable(c *entity.CVContent) string {
	seen := map[rune]bool{}
	var out []string
	texts := []string{c.Contact.Name, c.Contact.City, c.Summary.Text}
	for _, it := range included(c) {
		texts = append(append(texts, it.Title, it.Organization), it.Bullets...)
	}
	for _, t := range texts {
		for _, r := range t {
			if unicode.IsPrint(r) && r != ' ' && !seen[r] && clean(string(r)) == "" {
				seen[r] = true
				out = append(out, string(r))
			}
		}
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return strings.Join(out, " ")
}

func checkATS(c *entity.CVContent, l Layout) Criterion {
	cr := Criterion{Key: "ats", Title: "Keterbacaan ATS & format", weight: 15,
		Why: "Banyak perusahaan memakai sistem yang membaca teks CV sebelum HRD. Isi yang tidak tercetak atau tidak terbaca tidak ikut dinilai."}
	if n := len(l.Trimmed); n > 0 {
		var names []string
		for _, t := range l.Trimmed {
			names = append(names, t.Title)
		}
		cr.add("%d kegiatan tidak muat di CV ATS: %s. Matikan kegiatan yang kurang relevan atau persingkat poinnya.", n, strings.Join(names, ", "))
	}
	if l.BulletsCut {
		cr.add("Sebagian poin tidak tercetak karena halaman penuh. Pilih 2 poin terkuat untuk setiap kegiatan.")
	}
	if s := unprintable(c); s != "" {
		cr.add("Karakter ini tidak bisa dicetak di CV ATS: %s. Hapus atau ganti dengan huruf biasa.", s)
	}
	cr.settle("Satu kolom, judul bagian standar, dan semua isi muat.", "Ada isi yang tidak tercetak di CV ATS.")
	return cr
}

func checkContact(c *entity.CVContent) Criterion {
	cr := Criterion{Key: "contact", Title: "Kontak & identitas", weight: 10,
		Why: "HRD perlu tahu siapa kamu dan cara menghubungimu. Data pribadi seperti NIK tidak diperlukan untuk menyaring CV."}
	for _, f := range []struct{ name, value string }{
		{"Nama", c.Contact.Name}, {"Email", c.Contact.Email}, {"Nomor HP", c.Contact.Phone}, {"Kota domisili", c.Contact.City},
	} {
		if strings.TrimSpace(f.value) == "" {
			cr.add("%s belum diisi.", f.name)
		}
	}
	if e := strings.TrimSpace(c.Contact.Email); e != "" {
		if a, err := mail.ParseAddress(e); err != nil || a.Address != e || !strings.Contains(e[strings.LastIndex(e, "@")+1:], ".") {
			cr.add("Format email belum benar. Periksa lagi alamat email di CV.")
		}
	}
	texts := []string{c.Summary.Text}
	for _, it := range included(c) {
		texts = append(texts, it.Bullets...)
	}
	all := strings.Join(texts, "\n")
	if nationalID.MatchString(all) {
		cr.add("Ada angka 16 digit yang mirip NIK. Hapus NIK dari CV.")
	}
	if privateData.MatchString(all) {
		cr.add("Ada data pribadi seperti tanggal lahir atau status pernikahan. Hapus jika lowongan tidak memintanya.")
	}
	cr.settle("Nama, email, nomor HP, dan kota sudah lengkap.", "Kontak perlu dirapikan.")
	return cr
}

func checkSummary(c *entity.CVContent, findings []entity.CVFinding, known map[string]bool) Criterion {
	cr := Criterion{Key: "summary", Title: "Ringkasan", weight: 10,
		Why: "Ringkasan ada di bagian atas, tempat HRD mulai membaca. Isinya posisi tujuan, bidang studi, dan bukti terkuatmu."}
	text := strings.TrimSpace(c.Summary.Text)
	if text == "" {
		cr.add("Ringkasan masih kosong. Tulis 2 sampai 4 kalimat tentang tujuan dan bukti terkuatmu.")
	} else if n := sentences(text); n < 2 || n > 4 {
		cr.add("Ringkasan berisi %d kalimat. Usahakan 2 sampai 4 kalimat.", n)
	}
	for _, f := range findings {
		if f.ActivityID == "summary" && strings.TrimSpace(f.Before) == text && text != "" {
			cr.Issues = append(cr.Issues, Issue{Text: f.Issue, ActivityID: "summary", Title: "Ringkasan", Before: f.Before, Suggestion: f.Suggestion})
		}
	}
	cr.settle("Ringkasan sudah jelas dan panjangnya pas.", "Ringkasan masih bisa diperkuat.")
	if cr.Status == StatusGood && !known[textKey(text)] {
		cr.uncheck("Panjangnya sudah pas. Isinya belum dinilai AI.")
	}
	return cr
}

func (c *Criterion) uncheck(analysis string) {
	c.Status, c.Analysis, c.share = StatusUnchecked, analysis, 0
}

func sentences(text string) int {
	n := 0
	for _, s := range sentenceBreak.Split(text, -1) {
		if strings.TrimSpace(s) != "" {
			n++
		}
	}
	return n
}

func checkExperience(c *entity.CVContent, findings []entity.CVFinding, known map[string]bool) Criterion {
	cr := Criterion{Key: "experience", Title: "Pengalaman & bukti dampak", weight: 30,
		Why: "HRD mencari bukti: apa yang kamu kerjakan, caranya, dan hasilnya. Peran, organisasi, dan tanggal membuat bukti itu bisa dicek."}
	items := included(c)
	if len(items) == 0 {
		cr.add("Belum ada kegiatan yang dimasukkan ke CV.")
	}
	unknown := 0
	for _, it := range items {
		add := func(before, suggestion, format string, args ...any) {
			cr.Issues = append(cr.Issues, Issue{Text: fmt.Sprintf(format, args...), ActivityID: it.ActivityID, Title: it.Title, Before: before, Suggestion: suggestion})
		}
		if strings.TrimSpace(it.Organization) == "" && (it.Section == "experience" || it.Section == "organization") {
			add("", "", "Nama organisasi atau perusahaan belum diisi.")
		}
		if it.End != "" && it.End < it.Start {
			add("", "", "Tanggal selesai lebih awal daripada tanggal mulai. Perbaiki tanggalnya di Portofolio; draf berikutnya memakai tanggal baru.")
		}
		if len(it.Bullets) == 0 {
			add("", "", "Kegiatan ini belum punya poin. Tulis apa yang kamu kerjakan dan hasilnya.")
		}
		for _, b := range it.Bullets {
			found := false
			for _, f := range findings {
				if f.ActivityID == it.ActivityID && strings.TrimSpace(f.Before) == strings.TrimSpace(b) {
					add(b, f.Suggestion, "%s", f.Issue)
					found = true
					break
				}
			}
			// The AI's finding already covers this bullet.
			if !found && weakStart.MatchString(strings.TrimSpace(b)) {
				add(b, "", "Awali poin dengan kata kerja yang menunjukkan aksimu, misalnya \"Menyusun\" atau \"Menganalisis\".")
			}
			if !found && utf8.RuneCountInString(b) > longBullet {
				add(b, "", "Poin ini lebih dari 200 karakter. Persingkat supaya muat sekitar 2 baris.")
			}
			if !known[textKey(b)] {
				unknown++
			}
		}
	}
	cr.settle("Poinmu jelas, dan peran serta tanggalnya lengkap.", fmt.Sprintf("Ada %d hal yang bisa diperkuat.", len(cr.Issues)))
	if cr.Status == StatusGood && unknown > 0 {
		cr.uncheck(fmt.Sprintf("Data kegiatan lengkap. %d poin belum dinilai AI.", unknown))
	}
	return cr
}

// cvText is what a recruiter or an ATS can search in the CV.
func cvText(c *entity.CVContent, withSkills bool) string {
	var parts []string
	for _, it := range included(c) {
		parts = append(append(parts, it.Title, it.Name), it.Bullets...)
	}
	if withSkills {
		parts = append(parts, c.Summary.Text)
		parts = append(append(append(parts, c.Skills.Hard...), c.Skills.Tools...), c.Skills.Soft...)
	}
	return strings.Join(parts, "\n")
}

func checkKeywords(c *entity.CVContent, k Keywords) Criterion {
	cr := Criterion{Key: "keywords", Title: "Kata kunci posisi target", weight: 20,
		Why: "Sistem ATS dan HRD mencari nama skill yang dibutuhkan posisi itu di dalam CV."}
	if len(k.Job) > 0 {
		return cr.countJob(c, k.Job)
	}
	if len(k.Names) == 0 {
		cr.uncheck("Posisi ini belum ada di Kamus Karier, jadi kata kuncinya tidak dinilai.")
		return cr
	}
	text := cvText(c, true)
	var missing []string
	for _, name := range k.Names {
		if !mentionsKeyword(text, name) {
			missing = append(missing, name)
		}
	}
	found := len(k.Names) - len(missing)
	cr.share = float64(found) / float64(len(k.Names))
	cr.Analysis = fmt.Sprintf("%d dari %d skill untuk %s di Kamus Karier ada di CV-mu.", found, len(k.Names), k.Profession)
	if cr.share >= enoughShare {
		cr.Status = StatusGood
		return cr
	}
	cr.Status = StatusImprove
	cr.add("Belum ada di CV: %s. Tambahkan hanya yang benar-benar kamu kuasai.", strings.Join(missing, ", "))
	return cr
}

// countJob counts what the job ad asks for, by the same rules as JobFit.
func (cr Criterion) countJob(c *entity.CVContent, job []entity.CVJobRequirement) Criterion {
	cr.Title = "Skill yang diminta lowongan"
	cr.Why = "Sistem ATS dan HRD mencari nama skill di iklan lowongan itu di dalam CV."
	var missing []string
	for _, r := range job {
		if matchRequirement(r, &entity.CVDocument{Content: *c}, nil).Status != JobInCV {
			missing = append(missing, r.Label)
		}
	}
	found := len(job) - len(missing)
	cr.share = float64(found) / float64(len(job))
	cr.Analysis = fmt.Sprintf("%d dari %d skill yang diminta lowongan ini ada di CV-mu.", found, len(job))
	if cr.share >= enoughShare {
		cr.Status = StatusGood
		return cr
	}
	cr.Status = StatusImprove
	cr.add("Belum ada di CV: %s. Tambahkan hanya yang benar-benar kamu kuasai.", strings.Join(missing, ", "))
	return cr
}

func checkSkillProof(c *entity.CVContent) Criterion {
	cr := Criterion{Key: "skills", Title: "Skill yang didukung bukti", weight: 10,
		Why: "Skill yang juga disebut di pengalaman lebih mudah dipercaya daripada skill yang hanya ada di daftar."}
	skills := append(append([]string{}, c.Skills.Hard...), c.Skills.Tools...)
	if len(skills) == 0 {
		cr.add("Belum ada hard skill atau tools di CV.")
		cr.settle("", "Daftar skill masih kosong.")
		return cr
	}
	text := cvText(c, false)
	var missing []string
	for _, s := range skills {
		if !mentionsKeyword(text, s) {
			missing = append(missing, s)
		}
	}
	found := len(skills) - len(missing)
	cr.share = float64(found) / float64(len(skills))
	cr.Analysis = fmt.Sprintf("%d dari %d hard skill dan tools disebut di kegiatanmu.", found, len(skills))
	if cr.share >= enoughShare {
		cr.Status = StatusGood
		return cr
	}
	cr.Status = StatusImprove
	cr.add("Belum disebut di kegiatan mana pun: %s. Jika memang kamu pakai, tulis di poin kegiatannya.", strings.Join(missing, ", "))
	return cr
}

func checkEducationQuality(c *entity.CVContent) Criterion {
	cr := Criterion{Key: "education", Title: "Kelengkapan pendidikan", weight: 5,
		Why: "Jurusan dan tahun lulus sering menjadi syarat minimum lowongan."}
	if len(c.Education) == 0 {
		cr.add("Belum ada data pendidikan di CV.")
	}
	for _, e := range c.Education {
		var missing []string
		for _, f := range []struct{ name, value string }{
			{"nama institusi", e.Institution}, {"program studi", e.Program}, {"tanggal mulai", e.Start}, {"tanggal lulus", e.End},
		} {
			// Kurikulum Merdeka has no majors, so SMA/MA may leave it empty.
			if f.name == "program studi" && strings.HasPrefix(e.Level, "SMA") {
				continue
			}
			if strings.TrimSpace(f.value) == "" {
				missing = append(missing, f.name)
			}
		}
		if len(missing) > 0 {
			cr.add("%s: %s belum diisi. Lengkapi di Jejak Studi; draf berikutnya memakai data baru.", e.Level, strings.Join(missing, ", "))
		}
	}
	cr.settle("Institusi, program studi, dan tanggalnya lengkap.", "Data pendidikan belum lengkap.")
	return cr
}

// internalScore is the 0..100 number of the plan's weights over the assessed
// criteria. It is stored for calibration with recruiters and never sent.
func (r Report) internalScore() int {
	total, weight := 0.0, 0
	for _, c := range r.Criteria {
		if c.Status != StatusUnchecked {
			total += float64(c.weight) * c.share
			weight += c.weight
		}
	}
	if weight == 0 {
		return 0
	}
	return int(total/float64(weight)*100 + 0.5)
}

// keywords finds the profession whose name or alias the position contains,
// preferring the longest: "Backend Engineer Intern" is a Backend Engineer.
func (s *Service) keywords(ctx context.Context, position string) (Keywords, error) {
	db := s.db.WithContext(ctx)
	var names []struct {
		ID    int64
		Name  string
		Label string
	}
	if err := db.Raw(`SELECT id, name, name AS label FROM professions
		UNION ALL SELECT p.id, p.name, a.alias_name FROM profession_aliases a JOIN professions p ON p.id = a.profession_id
		ORDER BY id, label`).Scan(&names).Error; err != nil {
		return Keywords{}, err
	}
	var id int64
	out, best := Keywords{}, 0
	for _, n := range names {
		if len(n.Label) > best && mentions(position, n.Label) {
			id, out.Profession, best = n.ID, n.Name, len(n.Label)
		}
	}
	if best == 0 {
		return out, nil
	}
	err := db.Raw(`SELECT name FROM (
		SELECT s.name FROM profession_skill_rels r JOIN skills s ON s.id = r.skill_id
			WHERE r.profession_id = ? AND r.skill_type = 'hard' AND r.priority = 'wajib'
		UNION SELECT t.name FROM profession_tool_rels r JOIN tools t ON t.id = r.tool_id
			WHERE r.profession_id = ? AND r.usage_type = 'wajib') k ORDER BY name`, id, id).Scan(&out.Names).Error
	return out, err
}

func (s *Service) report(ctx context.Context, doc *entity.CVDocument) (Report, error) {
	k, err := s.keywords(ctx, doc.TargetPosition)
	if err != nil {
		return Report{}, dbFailure(err)
	}
	if doc.Job != nil {
		if k.Job, err = s.jobSkills(ctx, doc); err != nil {
			return Report{}, dbFailure(err)
		}
	}
	layout, err := Measure(doc, VariantATS)
	if err != nil {
		return Report{}, Failure{Status: http.StatusInternalServerError, Code: "pdf_failed", Message: "CV belum bisa dicek. Coba lagi."}
	}
	return Check(doc, layout, k), nil
}

// Quality is the current report of a CV; it costs nothing.
func (s *Service) Quality(ctx context.Context, userID, id uuid.UUID) (Report, error) {
	doc, err := s.Get(ctx, userID, id)
	if err != nil {
		return Report{}, err
	}
	return s.report(ctx, doc)
}

func scoreRequest(doc *entity.CVDocument) AIScoreRequest {
	req := AIScoreRequest{Language: doc.Language, TargetPosition: doc.TargetPosition,
		Education: aiEducation(doc.Content.Education), Summary: doc.Content.Summary.Text, Items: []AIScoreItem{}}
	for _, it := range included(&doc.Content) {
		req.Items = append(req.Items, AIScoreItem{ID: it.ActivityID, Section: it.Section, Title: it.Title, Name: it.Name,
			Organization: it.Organization, Original: it.Original, Bullets: it.Bullets})
	}
	return req
}

// Review asks the AI to judge the writing; a failed one is not counted.
func (s *Service) Review(ctx context.Context, userID, id uuid.UUID) (Report, error) {
	doc, err := s.Get(ctx, userID, id)
	if err != nil {
		return Report{}, err
	}
	if err := s.adultOnly(ctx, userID); err != nil {
		return Report{}, err
	}
	if s.scorer == nil {
		return Report{}, Failure{Status: http.StatusServiceUnavailable, Code: "cv_unavailable", Message: "Penilaian AI belum tersedia."}
	}
	req := scoreRequest(doc)
	bullets := 0
	for _, it := range req.Items {
		bullets += len(it.Bullets)
	}
	if strings.TrimSpace(req.Summary) == "" && bullets == 0 {
		return Report{}, Failure{Status: http.StatusUnprocessableEntity, Code: "nothing_to_review", Message: "Isi ringkasan atau poin kegiatan dulu."}
	}

	err = s.useReview(ctx, s.db.Model(&entity.CVDocument{}).Where("id = ? AND user_id = ?", id, userID), MaxReviews,
		Failure{Status: http.StatusConflict, Code: "review_limit",
			Message: fmt.Sprintf("Penilaian AI untuk draf ini sudah dipakai %d kali. Cek otomatis tetap diperbarui setiap kali CV disimpan.", MaxReviews)},
		func(ctx context.Context) (*entity.CVReview, error) {
			answer, err := s.scorer.Score(ctx, req)
			if err != nil {
				return nil, Failure{Status: http.StatusServiceUnavailable, Code: "cv_ai_unavailable",
					Message: "CV belum bisa dinilai. Jatah penilaianmu tidak berkurang. Coba lagi sebentar."}
			}
			doc.Review = s.newReview(answer, textKeys(&doc.Content))
			judged, err := s.report(ctx, doc)
			if err != nil {
				return nil, err
			}
			doc.Review.InternalScore = judged.internalScore()
			return doc.Review, nil
		})
	if err != nil {
		return Report{}, err
	}
	// Read again: the user may have edited the CV while the AI was working.
	return s.Quality(context.WithoutCancel(ctx), userID, id)
}

func (s *Service) newReview(answer AIScoreResponse, known []string) *entity.CVReview {
	review := &entity.CVReview{At: s.now(), Findings: []entity.CVFinding{}, Known: known}
	for _, f := range answer.Findings {
		review.Findings = append(review.Findings, entity.CVFinding{ActivityID: f.ID, Before: f.Before, Issue: f.Issue, Suggestion: f.Suggestion})
		if f.Suggestion != "" {
			review.Known = append(review.Known, textKey(f.Suggestion))
		}
	}
	return review
}

// useReview spends one review of row (a query for a single row with the
// columns review and reviews_used). It is reserved first, so parallel requests
// cannot exceed the limit, and given back when no review comes out of ask.
func (s *Service) useReview(ctx context.Context, row *gorm.DB, limit int, spent Failure, ask func(context.Context) (*entity.CVReview, error)) error {
	// A paid-for answer is kept even if the app stops waiting.
	ctx = context.WithoutCancel(ctx)
	db := row.Session(&gorm.Session{Context: ctx})
	res := db.Where("reviews_used < ?", limit).UpdateColumn("reviews_used", gorm.Expr("reviews_used + 1"))
	if res.Error != nil {
		return dbFailure(res.Error)
	}
	if res.RowsAffected == 0 {
		return spent
	}
	review, err := ask(ctx)
	if err == nil {
		if e := db.UpdateColumn("review", review).Error; e != nil {
			err = dbFailure(e)
		}
	}
	if err != nil {
		db.Where("reviews_used > 0").UpdateColumn("reviews_used", gorm.Expr("reviews_used - 1"))
	}
	return err
}
