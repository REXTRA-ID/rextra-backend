package cv

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// LinkTTL is how long a PDF download link works. The app opens it at once.
const LinkTTL = 10 * time.Minute

func linkSignature(payload string) string {
	mac := hmac.New(sha256.New, []byte("cv-pdf:"+os.Getenv("JWT_SECRET")))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// SignLink signs "document|user|expiry|variant" for a download link the
// browser can open without the app's Bearer token.
func SignLink(docID, userID uuid.UUID, variant string, expires time.Time) string {
	payload := docID.String() + "|" + userID.String() + "|" + strconv.FormatInt(expires.Unix(), 10) + "|" + variant
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + linkSignature(payload)
}

// parseLink reads a signed link. Links signed before variants existed have
// three parts and are ATS links.
func parseLink(token string, now time.Time) (docID, userID uuid.UUID, variant string, ok bool) {
	encoded, sig, found := strings.Cut(token, ".")
	if !found {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || !hmac.Equal([]byte(sig), []byte(linkSignature(string(raw)))) {
		return
	}
	parts := strings.Split(string(raw), "|")
	switch {
	case len(parts) == 3:
		variant = VariantATS
	case len(parts) == 4 && (parts[3] == VariantATS || parts[3] == VariantProfessional):
		variant = parts[3]
	default:
		return
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || now.Unix() > exp {
		return
	}
	d, err1 := uuid.Parse(parts[0])
	u, err2 := uuid.Parse(parts[1])
	if err1 != nil || err2 != nil {
		return
	}
	return d, u, variant, true
}

type PDFLink struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
	Variant   string `json:"variant"`
}

func photoRequired() Failure {
	return Failure{Status: http.StatusConflict, Code: "photo_required", Message: "Tambahkan foto dulu untuk CV Profesional."}
}

// PDFLink signs a download link for one variant. "" means ATS. The
// Profesional variant needs the user's photo.
func (s *Service) PDFLink(ctx context.Context, userID, id uuid.UUID, variant string) (PDFLink, error) {
	if variant == "" {
		variant = VariantATS
	}
	if variant != VariantATS && variant != VariantProfessional {
		return PDFLink{}, Failure{Status: http.StatusUnprocessableEntity, Code: "invalid_variant", Message: "Pilih CV ATS atau CV Profesional."}
	}
	if _, err := s.Get(ctx, userID, id); err != nil {
		return PDFLink{}, err
	}
	if variant == VariantProfessional {
		info, err := s.PhotoInfo(ctx, userID)
		if err != nil {
			return PDFLink{}, err
		}
		if !info.HasPhoto {
			return PDFLink{}, photoRequired()
		}
	}
	expires := s.now().Add(LinkTTL)
	u := strings.TrimRight(os.Getenv("APP_URL"), "/") + "/cv-documents/pdf?token=" + url.QueryEscape(SignLink(id, userID, variant, expires))
	return PDFLink{URL: u, ExpiresAt: expires.UTC().Format(time.RFC3339), Variant: variant}, nil
}

var nonWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

// FileName is ASCII only, e.g. CV_Sari_Uji_ATS.pdf or CV_Sari_Uji_Profesional.pdf.
func FileName(name, variant string) string {
	suffix := "ATS"
	if variant == VariantProfessional {
		suffix = "Profesional"
	}
	n := strings.Trim(nonWord.ReplaceAllString(name, "_"), "_")
	if n == "" {
		return "CV_" + suffix + ".pdf"
	}
	return "CV_" + n + "_" + suffix + ".pdf"
}

// PDFByToken renders the PDF a signed link points to.
func (s *Service) PDFByToken(ctx context.Context, token string) ([]byte, string, error) {
	docID, userID, variant, ok := parseLink(token, s.now())
	if !ok {
		return nil, "", Failure{Status: http.StatusBadRequest, Code: "invalid_link", Message: "Tautan unduhan tidak berlaku. Unduh ulang dari aplikasi."}
	}
	doc, err := s.Get(ctx, userID, docID)
	if err != nil {
		return nil, "", err
	}
	var photo []byte
	if variant == VariantProfessional {
		// The photo as it is now; deleted since the link was made → refuse.
		if photo, err = s.PhotoImage(ctx, userID); err != nil {
			var f Failure
			if errors.As(err, &f) && f.Code == "photo_not_found" {
				return nil, "", photoRequired()
			}
			return nil, "", err
		}
	}
	out, _, err := Render(doc, variant, photo)
	if err != nil {
		return nil, "", Failure{Status: http.StatusInternalServerError, Code: "pdf_failed", Message: "PDF belum bisa dibuat. Coba lagi."}
	}
	return out, FileName(doc.Content.Contact.Name, variant), nil
}
