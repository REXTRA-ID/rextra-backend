package service

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/weblink"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// MaxLinks is how many links a profile keeps; a CV shows at most four.
const MaxLinks = 10

type platform struct {
	domains []string // empty: any website
	profile string   // URL for a bare username, %s = username
}

// Platforms are the link kinds the CV generator knows. Social platforms
// accept a bare username; "portfolio" and "other" take any website.
var Platforms = map[string]platform{
	"linkedin":  {[]string{"linkedin.com"}, "https://www.linkedin.com/in/%s"},
	"github":    {[]string{"github.com"}, "https://github.com/%s"},
	"gitlab":    {[]string{"gitlab.com"}, "https://gitlab.com/%s"},
	"kaggle":    {[]string{"kaggle.com"}, "https://www.kaggle.com/%s"},
	"behance":   {[]string{"behance.net"}, "https://www.behance.net/%s"},
	"dribbble":  {[]string{"dribbble.com"}, "https://dribbble.com/%s"},
	"instagram": {[]string{"instagram.com"}, "https://instagram.com/%s"},
	"tiktok":    {[]string{"tiktok.com"}, "https://tiktok.com/@%s"},
	"x":         {[]string{"x.com", "twitter.com"}, "https://x.com/%s"},
	"youtube":   {[]string{"youtube.com"}, "https://youtube.com/@%s"},
	"medium":    {[]string{"medium.com"}, "https://medium.com/@%s"},
	"portfolio": {},
	"other":     {},
}

var username = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

type (
	ProfileLinkService interface {
		List(ctx context.Context, userID string) ([]dto_response.ProfileLink, error)
		Replace(ctx context.Context, userID string, req dto_request.ProfileLinksRequest) ([]dto_response.ProfileLink, error)
	}
	profileLinkService struct{ db *gorm.DB }
)

func New(db *gorm.DB) ProfileLinkService { return &profileLinkService{db: db} }

func invalid(format string, a ...any) error {
	return myerror.InvalidRequest(fmt.Errorf(format, a...))
}

// normalize turns what the user typed into a link for the platform.
func normalize(name string, p platform, raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", invalid("%s: required", name)
	}
	if len(p.domains) > 0 && !strings.Contains(v, "/") && !hasDomain(strings.ToLower(v), p.domains) {
		u := strings.TrimPrefix(v, "@")
		if !username.MatchString(u) {
			return "", invalid("%s: use a username or a link to your %s profile", name, p.domains[0])
		}
		return fmt.Sprintf(p.profile, u), nil
	}
	link, err := weblink.Normalize(v)
	if err != nil {
		return "", invalid("%s: %s", name, err.Error())
	}
	if len(p.domains) > 0 {
		host := weblink.Host(link)
		if !hasDomain(host, p.domains) {
			return "", invalid("%s: must be a link to %s", name, p.domains[0])
		}
		// Only the platform's own home page is refused; a profile may live
		// on a subdomain (nama.medium.com) with no path.
		isHome := false
		for _, d := range p.domains {
			isHome = isHome || host == d
		}
		if u, err := url.Parse(link); err != nil || (isHome && strings.Trim(u.Path, "/") == "") {
			return "", invalid("%s: link to your profile, not the home page", name)
		}
	}
	return link, nil
}

func hasDomain(host string, domains []string) bool {
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func (s *profileLinkService) List(ctx context.Context, userID string) ([]dto_response.ProfileLink, error) {
	var rows []entity.UserLink
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("position ASC").Find(&rows).Error; err != nil {
		return nil, myerror.DatabaseError(err)
	}
	out := make([]dto_response.ProfileLink, 0, len(rows))
	for _, r := range rows {
		out = append(out, dto_response.ProfileLink{Platform: r.Platform, URL: r.URL})
	}
	return out, nil
}

func (s *profileLinkService) Replace(ctx context.Context, userID string, req dto_request.ProfileLinksRequest) ([]dto_response.ProfileLink, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, myerror.InvalidRequest(err)
	}
	if len(req.Links) > MaxLinks {
		return nil, invalid("links: at most %d links", MaxLinks)
	}
	rows := make([]entity.UserLink, 0, len(req.Links))
	seen := map[string]bool{}
	for i, in := range req.Links {
		name := strings.ToLower(strings.TrimSpace(in.Platform))
		p, ok := Platforms[name]
		if !ok {
			return nil, invalid("%s: unknown platform", name)
		}
		if seen[name] {
			return nil, invalid("%s: added more than once", name)
		}
		seen[name] = true
		link, err := normalize(name, p, in.URL)
		if err != nil {
			return nil, err
		}
		rows = append(rows, entity.UserLink{UserID: uid, Platform: name, URL: link, Position: i})
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", uid).Delete(&entity.UserLink{}).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return myerror.DatabaseError(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.List(ctx, userID)
}
