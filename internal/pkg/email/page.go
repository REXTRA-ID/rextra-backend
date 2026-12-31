package mailer

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"

	"rextra-backend/internal/pkg/invoice"
)

var (
	//go:embed page.html
	pageHTML     string
	pageTemplate = template.Must(template.New("page").Parse(pageHTML))

	//go:embed img/*.png
	pictures embed.FS
)

// Pictures of Rexi that can stand in the header of an email.
const (
	RexiLetter   = "rexi-surat.png"
	RexiLock     = "rexi-aman.png"
	RexiDocument = "rexi-dokumen.png"
)

type (
	// Page is one email in the REXTRA layout. Everything but Rexi and Title may
	// stay empty; all text is escaped.
	Page struct {
		Rexi    string
		Title   string
		Preview string // shown after the subject in the inbox
		Name    string
		Text    []string
		Rows    []Row
		Button  Button
		Note    string
	}

	Row struct{ Label, Value string }

	Button struct{ Label, Link string }
)

// SetPage makes the page the body of the email.
func (m Mailer) SetPage(p Page) Mailer {
	if _, err := pictures.ReadFile("img/" + p.Rexi); err != nil {
		m.Error = fmt.Errorf("email picture: %w", err)
		return m
	}
	if p.Name == "" {
		p.Name = "Sobat REXTRA"
	}
	var body bytes.Buffer
	if err := pageTemplate.Execute(&body, struct {
		Page
		Picture template.URL
		Phone   string
	}{p, template.URL("cid:" + p.Rexi), invoice.SupportPhone}); err != nil {
		m.Error = err
		return m
	}
	m.Body = body.String()
	return m
}
