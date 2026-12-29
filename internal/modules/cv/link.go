package cv

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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

// SignLink signs "document|user|expiry" for a download link the browser can
// open without the app's Bearer token.
func SignLink(docID, userID uuid.UUID, expires time.Time) string {
	payload := docID.String() + "|" + userID.String() + "|" + strconv.FormatInt(expires.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + linkSignature(payload)
}

func parseLink(token string, now time.Time) (docID, userID uuid.UUID, ok bool) {
	encoded, sig, found := strings.Cut(token, ".")
	if !found {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || !hmac.Equal([]byte(sig), []byte(linkSignature(string(raw)))) {
		return
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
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
	return d, u, true
}

type PDFLink struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}

func (s *Service) PDFLink(ctx context.Context, userID, id uuid.UUID) (PDFLink, error) {
	if _, err := s.Get(ctx, userID, id); err != nil {
		return PDFLink{}, err
	}
	expires := s.now().Add(LinkTTL)
	u := strings.TrimRight(os.Getenv("APP_URL"), "/") + "/cv-documents/pdf?token=" + url.QueryEscape(SignLink(id, userID, expires))
	return PDFLink{URL: u, ExpiresAt: expires.UTC().Format(time.RFC3339)}, nil
}

var nonWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

// FileName is ASCII only, e.g. CV_Sari_Uji_ATS.pdf.
func FileName(name string) string {
	n := strings.Trim(nonWord.ReplaceAllString(name, "_"), "_")
	if n == "" {
		return "CV_ATS.pdf"
	}
	return "CV_" + n + "_ATS.pdf"
}

// PDFByToken renders the PDF a signed link points to.
func (s *Service) PDFByToken(ctx context.Context, token string) ([]byte, string, error) {
	docID, userID, ok := parseLink(token, s.now())
	if !ok {
		return nil, "", Failure{Status: http.StatusBadRequest, Code: "invalid_link", Message: "Tautan unduhan tidak berlaku. Unduh ulang dari aplikasi."}
	}
	doc, err := s.Get(ctx, userID, docID)
	if err != nil {
		return nil, "", err
	}
	out, _, err := Render(doc)
	if err != nil {
		return nil, "", Failure{Status: http.StatusInternalServerError, Code: "pdf_failed", Message: "PDF belum bisa dibuat. Coba lagi."}
	}
	return out, FileName(doc.Content.Contact.Name), nil
}
