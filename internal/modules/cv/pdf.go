package cv

import (
	"bytes"
	"sort"
	"strings"

	"rextra-backend/internal/entity"

	"github.com/jung-kurt/gofpdf"
)

// Trimmed is an activity left out of the PDF to keep within the page limit.
type Trimmed struct {
	ActivityID string `json:"activity_id"`
	Title      string `json:"title"`
	Reason     string `json:"reason"` // not_relevant | oldest_relevant
}

// Layout says how the PDF fits the page limit (spec R11, K7).
type Layout struct {
	PagesAllowed int       `json:"pages_allowed"`
	Pages        int       `json:"pages"`
	BulletsCut   bool      `json:"bullets_cut"`
	Trimmed      []Trimmed `json:"trimmed"`
}

// MinRelevantForTwoPages: with this many relevant internships, independent
// studies, projects or competitions in the CV it may use two pages.
const MinRelevantForTwoPages = 4

var countsForLength = map[string]bool{"Magang": true, "Studi Independen": true, "Proyek": true, "Lomba": true}

type labels struct {
	summary, education, experience, project, organization, certification, skills, languages string
	hard, tools, soft, present, gpa                                                         string
	months                                                                                  [12]string
}

var labelsByLang = map[string]labels{
	"id": {"Ringkasan", "Pendidikan", "Pengalaman", "Proyek", "Organisasi", "Sertifikasi & Pelatihan", "Skill", "Bahasa",
		"Hard skill", "Tools", "Soft skill", "Sekarang", "IPK",
		[12]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}},
	"en": {"Summary", "Education", "Experience", "Projects", "Organizations", "Certifications & Training", "Skills", "Languages",
		"Technical skills", "Tools", "Soft skills", "Present", "GPA",
		[12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}},
}

// The core fonts are cp1252. Common symbols get an ASCII stand-in; any other
// character outside cp1252 (emoji, non-Latin scripts) is dropped rather than
// printed as a dot.
var replacements = map[rune]string{'→': "->", '←': "<-", '≥': ">=", '≤': "<=", '≈': "~", '×': "x", '✓': "", '✔': "", '★': "*", '\t': " "}

var cp1252Extra = map[rune]bool{
	'€': true, '‚': true, 'ƒ': true, '„': true, '…': true, '†': true, '‡': true, 'ˆ': true, '‰': true, 'Š': true, '‹': true,
	'Œ': true, 'Ž': true, '‘': true, '’': true, '“': true, '”': true, '•': true, '–': true, '—': true, '˜': true, '™': true,
	'š': true, '›': true, 'œ': true, 'ž': true, 'Ÿ': true,
}

func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteRune(' ')
		case r >= 0x20 && r < 0x7f, r >= 0xa0 && r <= 0xff, cp1252Extra[r]:
			b.WriteRune(r)
		default:
			if rep, ok := replacements[r]; ok {
				b.WriteString(rep)
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (l labels) month(v string) string {
	if len(v) != 7 {
		return ""
	}
	m := int(v[5]-'0')*10 + int(v[6]-'0')
	if m < 1 || m > 12 {
		return v[:4]
	}
	return l.months[m-1] + " " + v[:4]
}

func (l labels) period(start, end string, ongoing bool) string {
	s := l.month(start)
	e := l.month(end)
	if ongoing || e == "" {
		e = l.present
	}
	if s == "" {
		return e
	}
	if s == e {
		return s
	}
	return s + " – " + e
}

func displayURL(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	return strings.TrimSuffix(strings.TrimPrefix(u, "www."), "/")
}

// Variants of the same draft (spec 5.1).
const (
	VariantATS          = "ats"
	VariantProfessional = "professional"
)

// Render draws the CV in the given variant within its page limit and reports
// what was trimmed. photo is the owner's JPEG for the Profesional variant;
// without it a placeholder keeps the same layout. Unknown variants draw ATS.
func Render(doc *entity.CVDocument, variant string, photo []byte) ([]byte, Layout, error) {
	return render(doc, variant, photo, true)
}

// Measure is Render without writing the PDF: only the layout.
func Measure(doc *entity.CVDocument, variant string) (Layout, error) {
	_, layout, err := render(doc, variant, nil, false)
	return layout, err
}

// render lays the CV out, trimming until it fits. Attempts only count pages;
// the PDF (with its embedded font subset) is written once at the end.
func render(doc *entity.CVDocument, variant string, photo []byte, write bool) ([]byte, Layout, error) {
	st := atsStyle()
	if variant == VariantProfessional {
		st = professionalStyle(photo)
	}
	c := doc.Content
	layout := Layout{PagesAllowed: 1, Trimmed: []Trimmed{}}
	var items []entity.CVItem
	relevant := 0
	for _, it := range c.Items {
		if !it.Included {
			continue
		}
		items = append(items, it)
		if it.Relevant && countsForLength[it.Category] {
			relevant++
		}
	}
	if relevant >= MinRelevantForTwoPages {
		layout.PagesAllowed = 2
	}
	// Oldest first, so trimming takes the oldest.
	byAge := append([]entity.CVItem(nil), items...)
	sort.SliceStable(byAge, func(i, j int) bool { return byAge[i].Start < byAge[j].Start })

	bulletCap := maxBullets
	drop := map[string]bool{}
	attempt := func(write bool) ([]byte, int, error) {
		var keep []entity.CVItem
		for _, it := range items {
			if !drop[it.ActivityID] {
				keep = append(keep, it)
			}
		}
		return draw(doc, keep, bulletCap, st, write)
	}
	try := func() ([]byte, int, error) { return attempt(false) }
	_, pages, err := try()
	if err != nil {
		return nil, layout, err
	}
	// dropOldest drops the fewest of cands (oldest first) that makes the CV
	// fit. Dropping more never adds pages, so a binary search finds the same
	// count as dropping one by one, in far fewer layouts.
	dropOldest := func(cands []entity.CVItem, reason string) error {
		set := func(k int) {
			for i, it := range cands {
				drop[it.ActivityID] = i < k
			}
		}
		set(len(cands))
		_, fitPages, err := try()
		if err != nil {
			return err
		}
		lo, hi := 0, len(cands) // dropping lo does not fit
		if fitPages <= layout.PagesAllowed {
			for hi-lo > 1 {
				mid := (lo + hi) / 2
				set(mid)
				_, p, err := try()
				if err != nil {
					return err
				}
				if p <= layout.PagesAllowed {
					hi, fitPages = mid, p
				} else {
					lo = mid
				}
			}
		}
		set(hi)
		pages = fitPages
		for _, it := range cands[:hi] {
			layout.Trimmed = append(layout.Trimmed, Trimmed{ActivityID: it.ActivityID, Title: it.Title, Reason: reason})
		}
		return nil
	}
	for _, step := range []string{"not_relevant", "bullets", "oldest_relevant"} {
		if pages <= layout.PagesAllowed {
			break
		}
		if step == "bullets" {
			bulletCap, layout.BulletsCut = 2, true
			if _, pages, err = try(); err != nil {
				return nil, layout, err
			}
			continue
		}
		var cands []entity.CVItem
		for _, it := range byAge {
			if !drop[it.ActivityID] && (step == "not_relevant") != it.Relevant {
				cands = append(cands, it)
			}
		}
		if len(cands) == 0 {
			continue
		}
		if err := dropOldest(cands, step); err != nil {
			return nil, layout, err
		}
	}
	layout.Pages = pages
	if !write {
		return nil, layout, nil
	}
	out, _, err := attempt(true)
	if err != nil {
		return nil, layout, err
	}
	return out, layout, nil
}

var (
	ink    = [3]int{20, 24, 31}
	muted  = [3]int{75, 85, 99}
	accent = [3]int{0, 61, 165}
)

// style is what differs between the variants; the body is shared so both
// read in the same order.
type style struct {
	setup   func(pdf *gofpdf.Fpdf)
	family  string
	italic  string // "" when the family has no italic
	heading [3]int
	text    func(pdf *gofpdf.Fpdf) func(string) string
	header  func(pdf *gofpdf.Fpdf, doc *entity.CVDocument, l labels, text func(string) string)
	top     float64
}

func atsStyle() style {
	return style{
		family: "Helvetica", italic: "I", heading: accent, top: 16,
		text: func(pdf *gofpdf.Fpdf) func(string) string {
			tr := pdf.UnicodeTranslatorFromDescriptor("")
			return func(s string) string { return tr(clean(s)) }
		},
		header: atsHeader,
	}
}

func atsHeader(pdf *gofpdf.Fpdf, doc *entity.CVDocument, _ labels, text func(string) string) {
	c := doc.Content
	left, _, right, _ := pdf.GetMargins()
	width, _ := pdf.GetPageSize()
	content := width - left - right
	pdf.SetTextColor(ink[0], ink[1], ink[2])
	pdf.SetFont("Helvetica", "B", 18)
	pdf.CellFormat(content, 8, text(c.Contact.Name), "", 1, "L", false, 0, "")
	var contact []string
	for _, v := range []string{c.Contact.Email, c.Contact.Phone, c.Contact.City} {
		if strings.TrimSpace(v) != "" {
			contact = append(contact, v)
		}
	}
	pdf.SetTextColor(muted[0], muted[1], muted[2])
	pdf.SetFont("Helvetica", "", 9.5)
	if len(contact) > 0 {
		pdf.MultiCell(content, 4.6, text(strings.Join(contact, " | ")), "", "L", false)
	}
	var links []string
	for _, k := range c.Links {
		links = append(links, k.Label+": "+displayURL(k.URL))
	}
	if len(links) > 0 {
		pdf.MultiCell(content, 4.6, text(strings.Join(links, " | ")), "", "L", false)
	}
}

func draw(doc *entity.CVDocument, items []entity.CVItem, bulletCap int, st style, write bool) ([]byte, int, error) {
	c := doc.Content
	l, ok := labelsByLang[doc.Language]
	if !ok {
		l = labelsByLang["id"]
	}
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false) // keeps the text readable by ATS parsers and tests
	if st.setup != nil {
		st.setup(pdf)
	}
	pdf.SetMargins(18, st.top, 18)
	pdf.SetAutoPageBreak(true, 16)
	pdf.SetTitle(clean("CV "+c.Contact.Name+" - "+doc.TargetPosition), true)
	pdf.SetAuthor(clean(c.Contact.Name), true)
	text := st.text(pdf)
	color := func(v [3]int) { pdf.SetTextColor(v[0], v[1], v[2]) }
	font := func(styleStr string, size float64) {
		if styleStr == "I" {
			styleStr = st.italic
		}
		pdf.SetFont(st.family, styleStr, size)
	}
	pdf.AddPage()
	left, _, right, _ := pdf.GetMargins()
	width, _ := pdf.GetPageSize()
	content := width - left - right
	st.header(pdf, doc, l, text)
	// Later pages start at the normal top margin.
	pdf.SetTopMargin(16)

	heading := func(title string) {
		if pdf.GetY() > 270 {
			pdf.AddPage()
		}
		pdf.Ln(3.2)
		color(st.heading)
		font("B", 11)
		pdf.CellFormat(content, 5.6, text(title), "", 1, "L", false, 0, "")
		pdf.SetDrawColor(st.heading[0], st.heading[1], st.heading[2])
		pdf.SetLineWidth(0.3)
		y := pdf.GetY()
		pdf.Line(left, y, left+content, y)
		pdf.Ln(1.4)
		color(ink)
	}
	// row prints a bold title on the left and a date on the right.
	row := func(title, date string) {
		font("", 9.5)
		dateW := pdf.GetStringWidth(text(date)) + 1
		x, y := pdf.GetXY()
		font("B", 10)
		pdf.MultiCell(content-dateW-2, 5, text(title), "", "L", false)
		after := pdf.GetY()
		if date != "" {
			pdf.SetXY(x+content-dateW, y)
			font("", 9.5)
			color(muted)
			pdf.CellFormat(dateW, 5, text(date), "", 0, "R", false, 0, "")
			color(ink)
		}
		if after < y {
			after = y + 5 // the title moved to a new page
		}
		pdf.SetXY(x, after)
	}
	sub := func(s string) {
		if strings.TrimSpace(s) == "" {
			return
		}
		font("I", 9.5)
		color(muted)
		pdf.MultiCell(content, 4.6, text(s), "", "L", false)
		color(ink)
	}
	bullet := func(s string) {
		font("", 10)
		x := pdf.GetX()
		pdf.CellFormat(4, 4.9, text("•"), "", 0, "L", false, 0, "")
		pdf.SetLeftMargin(left + 4)
		pdf.MultiCell(content-4, 4.9, text(s), "", "L", false)
		pdf.SetLeftMargin(left)
		pdf.SetX(x)
	}
	para := func(s string) {
		font("", 10)
		pdf.MultiCell(content, 5, text(s), "", "L", false)
	}

	if s := strings.TrimSpace(c.Summary.Text); s != "" {
		heading(l.summary)
		para(s)
	}
	if len(c.Education) > 0 {
		heading(l.education)
		for _, e := range c.Education {
			title := e.Program
			if e.Institution != "" {
				if title != "" {
					title += " — "
				}
				title += e.Institution
			}
			row(title, l.period(e.Start, e.End, e.Ongoing))
			detail := e.Level
			if e.GPA != "" {
				detail += " | " + l.gpa + " " + e.GPA
			}
			sub(detail)
			pdf.Ln(0.8)
		}
	}
	for _, sec := range []struct{ key, title string }{
		{"experience", l.experience}, {"project", l.project}, {"organization", l.organization}, {"certification", l.certification},
	} {
		var list []entity.CVItem
		for _, it := range items {
			if it.Section == sec.key {
				list = append(list, it)
			}
		}
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].Start > list[j].Start })
		heading(sec.title)
		for _, it := range list {
			title := it.Title
			if it.Organization != "" {
				title += " — " + it.Organization
			}
			row(title, l.period(it.Start, it.End, false))
			var detail []string
			if it.Name != "" && it.Name != it.Title {
				detail = append(detail, it.Name)
			}
			if it.Location != "" {
				detail = append(detail, it.Location)
			}
			if it.ProofLink != "" {
				detail = append(detail, displayURL(it.ProofLink))
			}
			sub(strings.Join(detail, " | "))
			for i, b := range it.Bullets {
				if i == bulletCap {
					break
				}
				if strings.TrimSpace(b) != "" {
					bullet(b)
				}
			}
			pdf.Ln(1.2)
		}
	}
	var skillLines []string
	for _, g := range []struct {
		label string
		list  []string
	}{{l.hard, c.Skills.Hard}, {l.tools, c.Skills.Tools}, {l.soft, c.Skills.Soft}} {
		if len(g.list) > 0 {
			skillLines = append(skillLines, g.label+": "+strings.Join(g.list, ", "))
		}
	}
	if len(skillLines) > 0 {
		heading(l.skills)
		for _, s := range skillLines {
			para(s)
		}
	}
	if len(c.Languages) > 0 {
		heading(l.languages)
		var langs []string
		for _, lg := range c.Languages {
			if lg.Level != "" {
				langs = append(langs, lg.Name+" ("+lg.Level+")")
			} else {
				langs = append(langs, lg.Name)
			}
		}
		para(strings.Join(langs, ", "))
	}

	if !write {
		return nil, pdf.PageCount(), pdf.Error()
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), pdf.PageCount(), nil
}
