package controller

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"strings"

	"rextra-backend/internal/pkg/invoice"
	"rextra-backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

var (
	//go:embed verify_page.html
	verifyHTML string
	//go:embed rexi-berhasil.webp
	rexiDone []byte
	//go:embed rexi-gagal.webp
	rexiFailed []byte

	verifyTemplate = template.Must(template.New("verify").Parse(verifyHTML))
)

type verifyPage struct {
	Title, Text     string
	Logo, Rexi, App template.URL
	// Intent opens the same page as App on Android, only in REXTRA itself.
	Intent template.URL
	Web    string // the same step in a browser
}

func image(kind string, data []byte) template.URL {
	return template.URL("data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(data))
}

// wantsPage tells a browser that opened the link from the app, which calls the
// same address and reads JSON.
func wantsPage(ctx *gin.Context) bool {
	return strings.Contains(ctx.GetHeader("Accept"), "text/html")
}

// userWeb is a page of the web version of the phone app, or "" when it is not
// set up. The other website is for admins.
func userWeb(path string) string {
	base := strings.TrimRight(os.Getenv("USER_WEB_URL"), "/")
	if base == "" {
		return ""
	}
	return base + path
}

// sendVerifyPage shows the outcome and a button that opens the app. The app
// repeats the check with the same token, which is harmless.
func sendVerifyPage(ctx *gin.Context, token string, res response.Response) {
	page := verifyPage{
		Title: "Verifikasi berhasil",
		Text:  "Akun kamu sudah aktif. Buka aplikasi, lalu masuk.",
		Logo:  image("png", invoice.Wordmark()),
		Rexi:  image("webp", rexiDone),
		App:   template.URL("rextra://app/verifikasi-akun?token=" + url.QueryEscape(token)),
		Web:   userWeb("/login"),
	}
	if !res.Success {
		page.Web = ""
		page.Rexi = image("webp", rexiFailed)
		page.Title, page.Text = "Tautan tidak berlaku", "Tautan ini sudah lewat 24 jam atau tidak lengkap. Minta tautan baru di aplikasi."
		if res.StatusCode >= http.StatusInternalServerError {
			page.Title, page.Text, page.App = "Verifikasi belum berhasil", "Ada gangguan di server kami. Buka lagi tautan dari emailmu beberapa saat lagi.", ""
		}
	}
	sendPage(ctx, page, res)
}

// sendResetPage lets the owner of a working link choose where to set the new
// password. The page never uses up the link.
func sendResetPage(ctx *gin.Context, token string, res response.Response) {
	query := "?token=" + url.QueryEscape(token)
	web := userWeb("/forgot/new" + query)
	if web == "" {
		web = os.Getenv("FE_URL") + "/change-password" + query
	}
	page := verifyPage{
		Title: "Buat kata sandi baru",
		Text:  "Lanjutkan di aplikasi REXTRA. Kalau kamu memakai laptop atau belum memasang aplikasinya, lanjut di browser.",
		Logo:  image("png", invoice.Wordmark()),
		Rexi:  image("webp", rexiDone),
		App:   template.URL("rextra://app/forgot/new" + query),
		// Any app can claim rextra://, and this token is enough to take over the
		// account, so on Android the link names our app. Without the app the
		// browser goes to the web page.
		Intent: template.URL("intent://app/forgot/new" + query + "#Intent;scheme=rextra;package=id.rextra.student;S.browser_fallback_url=" + url.QueryEscape(web) + ";end"),
		Web:    web,
	}
	if !res.Success {
		// Without a token the app asks for the address and sends a new link.
		page.Rexi, page.App, page.Intent, page.Web = image("webp", rexiFailed), "rextra://app/forgot/new", "", ""
		page.Title, page.Text = "Tautan tidak berlaku", "Tautan ini sudah dipakai, lewat 24 jam, atau tidak lengkap. Minta tautan baru di aplikasi."
		if res.StatusCode >= http.StatusInternalServerError {
			page.Title, page.Text = "Halaman belum bisa dibuka", "Ada gangguan di server kami. Buka lagi tautan dari emailmu beberapa saat lagi."
			page.App = ""
		}
	}
	sendPage(ctx, page, res)
}

func sendPage(ctx *gin.Context, page verifyPage, res response.Response) {
	var body bytes.Buffer
	if err := verifyTemplate.Execute(&body, page); err != nil {
		response.NewFailed("failed show page", err).Send(ctx)
		return
	}
	ctx.Header("Cache-Control", "no-store")
	ctx.Header("Referrer-Policy", "no-referrer")
	res.SendPage(ctx, body.Bytes())
}
