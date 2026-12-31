package portfolio_profile

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/pkg/invoice"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

//go:embed page.html
var pageHTML string

var (
	pageTemplate = template.Must(template.New("page").Parse(pageHTML))
	logo         = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(invoice.Wordmark()))
	errNoPage    = errors.New("no public page")

	levels = map[string]string{"sma": "SMA/MA", "smk": "SMK", "d1": "D1", "d2": "D2", "d3": "D3", "d4": "D4", "s1": "S1", "s2": "S2", "s3": "S3",
		"profesi": "Profesi", "spesialis": "Spesialis"}
	platforms = map[string]string{"linkedin": "LinkedIn", "github": "GitHub", "gitlab": "GitLab", "kaggle": "Kaggle", "behance": "Behance",
		"dribbble": "Dribbble", "instagram": "Instagram", "tiktok": "TikTok", "x": "X", "youtube": "YouTube", "medium": "Medium", "portfolio": "Portofolio"}
	months = [...]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}
)

type (
	pageLink     struct{ Label, URL string }
	pageStudy    struct{ Title, Place, Period string }
	pageActivity struct {
		Name, Role, Place, Category, Period, Work, Result, Proof string
		Skills                                                   []string
	}
	page struct {
		Found          bool
		Logo           template.URL
		Name, Headline string
		Links          []pageLink
		Skills         []string
		Studies        []pageStudy
		Activities     []pageActivity
	}
)

func monthYear(t time.Time) string { return fmt.Sprintf("%s %d", months[t.Month()-1], t.Year()) }

func activityPeriod(a entity.PortfolioActivity) string {
	start := monthYear(a.StartDate)
	if !a.IsFinished {
		return start + " – sekarang"
	}
	if a.EndDate == nil || monthYear(*a.EndDate) == start {
		return start
	}
	return start + " – " + monthYear(*a.EndDate)
}

// load reads what the link shows. Unknown, switched off and under-age pages
// all look the same from outside.
func (s *Service) load(ctx context.Context, code string) (page, error) {
	db := s.db.WithContext(ctx)
	var p entity.PublicProfile
	err := db.Take(&p, "code = ? AND enabled", code).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return page{}, errNoPage
	}
	if err != nil {
		return page{}, err
	}
	var u entity.User
	if err := db.Take(&u, "id = ?", p.UserID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return page{}, errNoPage
	} else if err != nil {
		return page{}, err
	}
	if u.AgeAccess(s.now()) != entity.AIAllowed {
		return page{}, errNoPage
	}
	out := page{Found: true, Name: u.Fullname, Headline: p.Headline}
	if p.ShowLinks {
		var links []entity.UserLink
		if err := db.Where("user_id = ?", p.UserID).Order("position").Find(&links).Error; err != nil {
			return page{}, err
		}
		for _, l := range links {
			label := platforms[l.Platform]
			if label == "" {
				label = "Tautan"
			}
			out.Links = append(out.Links, pageLink{label, l.URL})
		}
	}
	if p.ShowEducation {
		var studies []entity.UserEducation
		if err := db.Where("user_id = ? AND status <> ?", p.UserID, entity.EducationPlanned).Order("start_month DESC").Find(&studies).Error; err != nil {
			return page{}, err
		}
		for _, e := range studies {
			out.Studies = append(out.Studies, study(e))
		}
	}
	if len(p.ActivityIDs) > 0 {
		var activities []entity.PortfolioActivity
		if err := db.Where("user_id = ? AND id IN ?", p.UserID, p.ActivityIDs).Order("start_date DESC, created_at DESC").Find(&activities).Error; err != nil {
			return page{}, err
		}
		seen := map[string]bool{}
		for _, a := range activities {
			item := pageActivity{Name: a.Name, Role: a.Role, Place: a.Organization, Category: a.Category, Period: activityPeriod(a),
				Work: a.Activities, Result: a.Outcomes, Skills: a.Skills}
			if p.ShowProof {
				item.Proof = a.ProofLink
			}
			out.Activities = append(out.Activities, item)
			for _, k := range a.Skills {
				if key := strings.ToLower(k); !seen[key] {
					seen[key] = true
					out.Skills = append(out.Skills, k)
				}
			}
		}
	}
	return out, nil
}

func study(e entity.UserEducation) pageStudy {
	title, place := levels[e.Level], e.Institution
	if e.Program != "" {
		title += " " + e.Program
	}
	if e.ExchangeProgram != "" {
		title, place = "Pertukaran pelajar: "+e.ExchangeProgram, e.HostInstitution
	}
	period := fmt.Sprintf("%d – %d", e.StartMonth.Year(), e.EndMonth.Year())
	if e.Status == entity.EducationOngoing {
		period = fmt.Sprintf("%d – sekarang", e.StartMonth.Year())
	}
	return pageStudy{title, place, period}
}

// servePage answers a shared link. The page runs no script and loads nothing
// from elsewhere, and search engines are asked not to list it.
func (s *Service) servePage(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	status := http.StatusOK
	data, err := s.load(c, c.Param("code"))
	switch {
	case errors.Is(err, errNoPage):
		status = http.StatusNotFound
	case err != nil:
		c.String(http.StatusInternalServerError, "Halaman belum bisa dibuka. Coba lagi sebentar.")
		return
	}
	data.Logo = logo
	var b bytes.Buffer
	if err := pageTemplate.Execute(&b, data); err != nil {
		c.String(http.StatusInternalServerError, "Halaman belum bisa dibuka. Coba lagi sebentar.")
		return
	}
	c.Data(status, "text/html; charset=utf-8", b.Bytes())
}
