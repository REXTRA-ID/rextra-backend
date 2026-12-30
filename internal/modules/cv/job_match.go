package cv

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"rextra-backend/internal/entity"
)

// Where a requirement of a job ad was found.
const (
	JobInCV        = "in_cv"
	JobInPortfolio = "in_portfolio" // the user has it, but the CV does not say so
	JobMissing     = "missing"
	JobSelf        = "self" // a CV cannot show it, or not clearly: the user decides
)

const maxEvidence = 160

// JobItem is one requirement compared with the CV.
type JobItem struct {
	Label      string `json:"label"`
	Quote      string `json:"quote"`
	Kind       string `json:"kind"`
	Preferred  bool   `json:"preferred"`
	Status     string `json:"status"`
	Evidence   string `json:"evidence"`    // the user's own text that shows it
	Source     string `json:"source"`      // where that text is
	ActivityID string `json:"activity_id"` // empty when it is not about one activity
	Hint       string `json:"hint"`
}

// mentionsAny finds a skill by the names the ad and Kamus Karier know. Unlike
// mentionsKeyword it never splits a name: "Riset & Analisis" is not "Riset".
func mentionsAny(text string, names []string) bool {
	for _, n := range names {
		if mentions(text, n) {
			return true
		}
		for _, term := range termGroups[termKey(n)] {
			if mentions(text, term) {
				return true
			}
		}
	}
	return false
}

// sentenceWith is the sentence of text that names the skill, or "".
func sentenceWith(text string, names []string) string {
	return sentenceWhere(text, func(s string) bool { return mentionsAny(s, names) })
}

func sentenceWhere(text string, match func(string) bool) string {
	for _, line := range strings.Split(text, "\n") {
		for _, s := range sentenceBreak.Split(line, -1) {
			if match(s) {
				return shorten(strings.TrimSpace(s))
			}
		}
	}
	return ""
}

func shorten(s string) string {
	if utf8.RuneCountInString(s) <= maxEvidence {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:maxEvidence])) + "…"
}

func matchRequirement(r entity.CVJobRequirement, doc *entity.CVDocument, activities []entity.PortfolioActivity) JobItem {
	it := JobItem{Label: r.Label, Quote: r.Quote, Kind: r.Kind, Preferred: r.Priority == "preferred", Status: JobSelf}
	switch r.Kind {
	case "skill", "tool":
		matchSkill(&it, append([]string{r.Label}, r.Terms...), &doc.Content, activities)
	case "language":
		matchLanguage(&it, &doc.Content)
	case "education":
		matchEducation(&it, &doc.Content)
	}
	return it
}

func matchSkill(it *JobItem, names []string, c *entity.CVContent, activities []entity.PortfolioActivity) {
	found := func(status, evidence, source, activityID, hint string) {
		it.Status, it.Evidence, it.Source, it.ActivityID, it.Hint = status, evidence, source, activityID, hint
	}
	for _, i := range included(c) {
		for _, b := range i.Bullets {
			if mentionsAny(b, names) {
				found(JobInCV, shorten(b), i.Title, i.ActivityID, "")
				return
			}
		}
		if mentionsAny(i.Title+"\n"+i.Name, names) {
			found(JobInCV, shorten(i.Name), i.Title, i.ActivityID, "")
			return
		}
	}
	if s := sentenceWith(c.Summary.Text, names); s != "" {
		found(JobInCV, s, "Ringkasan", "", "")
		return
	}
	skills := append(append(append([]string{}, c.Skills.Hard...), c.Skills.Tools...), c.Skills.Soft...)
	if mentionsAny(strings.Join(skills, "\n"), names) {
		found(JobInCV, "", "", "", "Baru ada di daftar skill. Kuatkan dengan menulis pemakaiannya di poin kegiatan.")
		return
	}

	inDraft := map[string]bool{}
	for _, i := range c.Items {
		inDraft[i.ActivityID] = true
		text := strings.Join(append([]string{i.Original, i.Title, i.Name}, i.Bullets...), "\n")
		if s := sentenceWith(text, names); s != "" {
			hint := "Ada di teks asli kegiatan ini, tetapi belum disebut di poin CV-mu."
			if !i.Included {
				hint = "Kegiatan ini tidak dimasukkan ke CV. Nyalakan di editor."
			}
			found(JobInPortfolio, s, i.Title, i.ActivityID, hint)
			return
		}
	}
	for _, a := range activities {
		s := sentenceWith(strings.Join([]string{a.Activities, a.Outcomes, a.Role, a.Name}, "\n"), names)
		if s == "" {
			continue
		}
		hint := "Ada di Portofolio, tetapi belum disebut di poin CV-mu."
		if !inDraft[a.ID.String()] {
			hint = "Kegiatan ini belum ada di draf ini. Versi CV untuk lowongan ini bisa memuatnya."
		}
		found(JobInPortfolio, s, a.Name, a.ID.String(), hint)
		return
	}
	it.Status = JobMissing
}

var languageNames = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(inggris|english)\b`),
	regexp.MustCompile(`(?i)\b(bahasa indonesia|indonesian)\b`),
	regexp.MustCompile(`(?i)\b(mandarin|chinese|tiongkok)\b`),
	regexp.MustCompile(`(?i)\b(jepang|japanese)\b`),
	regexp.MustCompile(`(?i)\b(korea|korean)\b`),
	regexp.MustCompile(`(?i)\b(arab|arabic)\b`),
	regexp.MustCompile(`(?i)\b(jerman|german)\b`),
	regexp.MustCompile(`(?i)\b(prancis|perancis|french)\b`),
	regexp.MustCompile(`(?i)\b(belanda|dutch)\b`),
	regexp.MustCompile(`(?i)\b(spanyol|spanish)\b`),
}

func matchLanguage(it *JobItem, c *entity.CVContent) {
	for _, name := range languageNames {
		if !name.MatchString(it.Quote + " " + it.Label) {
			continue
		}
		for _, l := range c.Languages {
			if name.MatchString(l.Name) {
				it.Status, it.Source, it.Evidence = JobInCV, "Bahasa", l.Name
				if l.Level != "" {
					it.Evidence += " (" + l.Level + ")"
				}
				return
			}
		}
		it.Status = JobMissing
		return
	}
}

var (
	degrees = []struct {
		rank int
		name *regexp.Regexp
	}{
		{1, regexp.MustCompile(`(?i)\b(SMA|SMK|SMU|SLTA|high school)\b`)},
		{2, regexp.MustCompile(`(?i)\b(D-?3|D-?III|diploma)\b`)},
		{3, regexp.MustCompile(`(?i)\b(D-?4|D-?IV|S-?1|sarjana|bachelor)\b`)},
		{4, regexp.MustCompile(`(?i)\b(S-?2|magister|master)\b`)},
		{5, regexp.MustCompile(`(?i)\b(S-?3|doktor|doctorate|PhD)\b`)},
	}
	gradePoint  = regexp.MustCompile(`(?i)\b(IPK|GPA)\b`)
	anyMajor    = regexp.MustCompile(`(?i)(semua|segala|berbagai) (jurusan|bidang|program studi)|(any|all) majors?`)
	forStudents = regexp.MustCompile(`(?i)\b(mahasiswa|mahasiswi|siswa|students?|undergraduates?|semester|magang|intern(ship)?)\b`)
)

// degreeRank is the lowest degree text names, 0 for none.
func degreeRank(text string) int {
	for _, d := range degrees {
		if d.name.MatchString(text) {
			return d.rank
		}
	}
	return 0
}

// matchEducation only answers when the degree and the major clearly fit;
// everything else is left to the user, never called missing.
func matchEducation(it *JobItem, c *entity.CVContent) {
	if gradePoint.MatchString(it.Quote) {
		return
	}
	for _, e := range c.Education {
		if degreeRank(e.Level) < degreeRank(it.Quote) || degreeRank(e.Level) == 0 {
			continue
		}
		if !anyMajor.MatchString(it.Quote) && !mentions(it.Quote, e.Program) {
			continue
		}
		if e.Ongoing && !forStudents.MatchString(it.Quote) {
			it.Hint = "Kamu masih kuliah. Periksa apakah lowongan ini menerima mahasiswa."
			if degreeRank(e.Level) == 1 {
				it.Hint = "Kamu masih sekolah. Periksa apakah lowongan ini menerima siswa."
			}
			continue
		}
		it.Status, it.Source, it.Hint = JobInCV, "Pendidikan", ""
		it.Evidence = strings.TrimSpace(e.Level + " " + e.Program)
		return
	}
}

var (
	recruitFee = regexp.MustCompile(`(?i)\b(biaya|uang|dana|deposit)\s+(pendaftaran|administrasi|registrasi|seragam|jaminan|akomodasi|travel|transportasi|pelatihan|training|tes|medical|mcu)\b`)
	mustPay    = regexp.MustCompile(`(?i)\b(membayar|dibayar|dibayarkan|bayar|transfer|ditransfer|mentransfer|menyetor|dikenakan|sebesar)\b|\brp\.?\s*\d`)
	notCharged = regexp.MustCompile(`(?i)\b(tidak|tanpa|bebas|gratis|ditanggung|jangan|never|no)\b`)
	adSentence = regexp.MustCompile(`[.!?]+\s+|\n`)
)

// asksForPayment says whether the ad seems to charge applicants. It is only a
// reason to be careful: silence never means the ad is safe.
func asksForPayment(text string) bool {
	for _, s := range adSentence.Split(text, -1) {
		if recruitFee.MatchString(s) && mustPay.MatchString(s) && !notCharged.MatchString(s) {
			return true
		}
	}
	return false
}

var (
	emailAddress = regexp.MustCompile(`[\w.+-]+@[\w-]+(\.[\w-]+)+`)
	digitRun     = regexp.MustCompile(`\+?\d[\d ()-]{7,18}\d`)
	phoneNumber  = regexp.MustCompile(`^(62|0[1-9])\d{7,12}$`)
	notDigit     = regexp.MustCompile(`\D`)
)

// maskContacts removes the recruiter's contact details before the ad goes to the AI.
func maskContacts(text string) string {
	text = emailAddress.ReplaceAllString(text, "[email]")
	return digitRun.ReplaceAllStringFunc(text, func(s string) string {
		if phoneNumber.MatchString(notDigit.ReplaceAllString(s, "")) {
			return "[nomor]"
		}
		return s
	})
}
