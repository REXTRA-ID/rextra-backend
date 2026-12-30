// Package invoice draws the REXTRA payment invoice (faktur) as a PDF.
package invoice

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
)

//go:embed logo/rextra_icon.png
var iconPNG []byte

//go:embed logo/rextra_wordmark.png
var wordmarkPNG []byte

// Wordmark is the REXTRA wordmark as a PNG.
func Wordmark() []byte { return wordmarkPNG }

// SupportPhone is the REXTRA support number (user's decision, 2026-12-28).
const SupportPhone = "0813 3887 458"

// Line is one purchased item.
type Line struct {
	Name   string
	Detail string
	Amount int64
}

// Invoice holds what a paid transaction's invoice shows.
type Invoice struct {
	TransactionID string
	CreatedAt     time.Time
	PaidAt        time.Time
	CustomerName  string
	CustomerEmail string
	PaymentMethod string
	Items         []Line
	Subtotal      int64
	Discount      int64
	Credit        int64
	AdminFee      int64
	Total         int64
}

// FileName is the download name of a transaction's invoice.
func FileName(transactionID string) string {
	return "Faktur-REXTRA-" + transactionID + ".pdf"
}

var wib = time.FixedZone("WIB", 7*60*60)

var months = []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

func when(t time.Time) string {
	l := t.In(wib)
	return fmt.Sprintf("%d %s %d, %02d.%02d WIB", l.Day(), months[l.Month()-1], l.Year(), l.Hour(), l.Minute())
}

// Rupiah writes 33500 as "Rp33.500".
func Rupiah(n int64) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return sign + "Rp" + b.String()
}

var (
	ink   = [3]int{31, 35, 40}
	body  = [3]int{74, 79, 87}
	line  = [3]int{220, 224, 230}
	blue  = [3]int{0, 87, 255}
	green = [3]int{23, 128, 61}
)

// Render draws the invoice. Text streams are left uncompressed so the
// invoice stays searchable and small.
func Render(inv Invoice) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.SetMargins(18, 18, 18)
	pdf.SetAutoPageBreak(true, 22)
	pdf.SetTitle("Faktur REXTRA "+inv.TransactionID, true)
	pdf.SetAuthor("REXTRA", true)
	// The core fonts are cp1252: — fits, → does not.
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	text := func(s string) string { return tr(strings.ReplaceAll(s, "→", "->")) }
	color := func(c [3]int) { pdf.SetTextColor(c[0], c[1], c[2]) }
	pdf.AddPage()
	left, _, right, _ := pdf.GetMargins()
	width, _ := pdf.GetPageSize()
	content := width - left - right

	// Header: REXTRA icon and wordmark, FAKTUR and its status on the right.
	opt := gofpdf.ImageOptions{ImageType: "PNG"}
	pdf.RegisterImageOptionsReader("icon", opt, bytes.NewReader(iconPNG))
	pdf.RegisterImageOptionsReader("wordmark", opt, bytes.NewReader(wordmarkPNG))
	pdf.ImageOptions("icon", left, 16, 0, 14, false, opt, 0, "")
	pdf.ImageOptions("wordmark", left+15, 20.5, 0, 6.5, false, opt, 0, "")
	pdf.SetXY(left, 15)
	pdf.SetFont("Helvetica", "B", 20)
	color(ink)
	pdf.CellFormat(content, 9, "FAKTUR", "", 2, "R", false, 0, "")
	pdf.SetFont("Helvetica", "B", 10)
	color(green)
	pdf.CellFormat(content, 6, "LUNAS", "", 2, "R", false, 0, "")
	pdf.SetDrawColor(line[0], line[1], line[2])
	pdf.Line(left, 36, width-right, 36)

	// Billed to, and the transaction facts.
	pdf.SetY(42)
	col := content / 2
	top := pdf.GetY()
	pdf.SetFont("Helvetica", "", 9)
	color(body)
	pdf.CellFormat(col, 5, "Ditagihkan kepada", "", 2, "", false, 0, "")
	pdf.SetFont("Helvetica", "B", 11)
	color(ink)
	pdf.MultiCell(col-4, 6, text(inv.CustomerName), "", "", false)
	pdf.SetFont("Helvetica", "", 10)
	pdf.MultiCell(col-4, 5, text(inv.CustomerEmail), "", "", false)
	leftEnd := pdf.GetY()

	facts := [][2]string{
		{"No. Transaksi", inv.TransactionID},
		{"Mulai Transaksi", when(inv.CreatedAt)},
		{"Tanggal Pembayaran", when(inv.PaidAt)},
		{"Kanal Pembayaran", inv.PaymentMethod},
	}
	y := top
	for _, f := range facts {
		pdf.SetXY(left+col, y)
		pdf.SetFont("Helvetica", "", 9)
		color(body)
		pdf.CellFormat(34, 5.5, f[0], "", 0, "", false, 0, "")
		pdf.SetFont("Helvetica", "B", 9)
		color(ink)
		pdf.CellFormat(col-34, 5.5, text(f[1]), "", 0, "R", false, 0, "")
		y += 6
	}
	if y < leftEnd {
		y = leftEnd
	}

	// Items.
	pdf.SetY(y + 8)
	pdf.SetFillColor(241, 243, 246)
	pdf.SetFont("Helvetica", "B", 9)
	color(body)
	amountCol := 40.0
	pdf.CellFormat(content-amountCol, 8, "  Item", "", 0, "", true, 0, "")
	pdf.CellFormat(amountCol, 8, "Harga  ", "", 1, "R", true, 0, "")
	for _, it := range inv.Items {
		rowTop := pdf.GetY() + 2
		pdf.SetXY(left+2, rowTop)
		pdf.SetFont("Helvetica", "B", 10)
		color(ink)
		pdf.MultiCell(content-amountCol-4, 5.5, text(it.Name), "", "", false)
		if it.Detail != "" {
			pdf.SetX(left + 2)
			pdf.SetFont("Helvetica", "", 9)
			color(body)
			pdf.MultiCell(content-amountCol-4, 5, text(it.Detail), "", "", false)
		}
		rowEnd := pdf.GetY()
		pdf.SetXY(left+content-amountCol, rowTop)
		pdf.SetFont("Helvetica", "B", 10)
		color(ink)
		pdf.CellFormat(amountCol-2, 5.5, Rupiah(it.Amount), "", 0, "R", false, 0, "")
		pdf.SetY(rowEnd + 2)
		pdf.Line(left, pdf.GetY(), width-right, pdf.GetY())
	}

	// Sums, right-aligned under the items.
	pdf.Ln(4)
	labelX := left + content - 95
	sum := func(label, value string, bold bool, c [3]int) {
		pdf.SetX(labelX)
		style := ""
		size := 10.0
		if bold {
			style, size = "B", 12
		}
		pdf.SetFont("Helvetica", style, size)
		color(body)
		if bold {
			color(ink)
		}
		pdf.CellFormat(55, 7, text(label), "", 0, "", false, 0, "")
		color(c)
		pdf.CellFormat(40, 7, value, "", 1, "R", false, 0, "")
	}
	sum(fmt.Sprintf("Subtotal (%d item)", len(inv.Items)), Rupiah(inv.Subtotal), false, ink)
	if inv.Discount > 0 {
		sum("Diskon", Rupiah(-inv.Discount), false, green)
	}
	if inv.Credit > 0 {
		sum("Kredit sisa paket", Rupiah(-inv.Credit), false, green)
	}
	if inv.AdminFee > 0 {
		sum("Biaya layanan", Rupiah(inv.AdminFee), false, ink)
	}
	pdf.Line(labelX, pdf.GetY()+1, width-right, pdf.GetY()+1)
	pdf.Ln(3)
	sum("Total Transaksi", Rupiah(inv.Total), true, blue)

	// Footer.
	pdf.Ln(14)
	pdf.SetFont("Helvetica", "", 9)
	color(body)
	pdf.MultiCell(content, 5, text("Faktur ini dibuat otomatis oleh REXTRA untuk transaksi "+inv.TransactionID+"."), "", "", false)
	pdf.MultiCell(content, 5, "Butuh bantuan? Hubungi WhatsApp REXTRA "+SupportPhone+".", "", "", false)

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
