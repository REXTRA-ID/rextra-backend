package cv

import (
	"bytes"
	_ "embed"
	"strings"

	"rextra-backend/internal/entity"

	"github.com/jung-kurt/gofpdf"
)

//go:embed fonts/Poppins-Regular.ttf
var poppinsRegular []byte

//go:embed fonts/Poppins-SemiBold.ttf
var poppinsSemiBold []byte

// REXTRA colours (app theme): navy header, blue accents.
var (
	navy      = [3]int{16, 37, 66}    // #102542
	brandBlue = [3]int{46, 107, 255}  // #2E6BFF, 4.6:1 on white
	paleBlue  = [3]int{214, 226, 255} // target position on navy
	slot      = [3]int{38, 58, 92}    // photo placeholder on navy
)

// Photo size on the page, 3:4.
const photoW, photoH = 30.0, 40.0

// cleanUTF8 keeps what Poppins can draw: Latin with diacritics (up to Latin
// Extended-A) and common punctuation. Emoji and other scripts are dropped.
func cleanUTF8(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(' ')
		case r >= 0x20 && r < 0x7f, r >= 0xa0 && r <= 0x17f, r >= 0x2010 && r <= 0x2026, r == '€', r == '™':
			b.WriteRune(r)
		default:
			if rep, ok := replacements[r]; ok {
				b.WriteString(rep)
			}
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func professionalStyle(photo []byte) style {
	return style{
		setup: func(pdf *gofpdf.Fpdf) {
			pdf.AddUTF8FontFromBytes("Poppins", "", poppinsRegular)
			pdf.AddUTF8FontFromBytes("Poppins", "B", poppinsSemiBold)
		},
		family: "Poppins", heading: brandBlue, top: 0,
		text: func(*gofpdf.Fpdf) func(string) string { return cleanUTF8 },
		header: func(pdf *gofpdf.Fpdf, doc *entity.CVDocument, l labels, text func(string) string) {
			professionalHeader(pdf, doc, text, photo)
		},
	}
}

type contactItem struct {
	icon string // mail | phone | pin | link
	text string
	link string
}

// professionalHeader draws a navy band with the photo on the left and the
// name, target position and contact lines (icon + text) on the right.
func professionalHeader(pdf *gofpdf.Fpdf, doc *entity.CVDocument, text func(string) string, photo []byte) {
	c := doc.Content
	const margin, pad, gap = 18.0, 12.0, 8.0
	pageW, _ := pdf.GetPageSize()
	textX := margin + photoW + gap
	textW := pageW - margin - textX

	var items []contactItem
	if v := strings.TrimSpace(c.Contact.Email); v != "" {
		items = append(items, contactItem{"mail", v, "mailto:" + v})
	}
	if v := strings.TrimSpace(c.Contact.Phone); v != "" {
		items = append(items, contactItem{"phone", v, ""})
	}
	if v := strings.TrimSpace(c.Contact.City); v != "" {
		items = append(items, contactItem{"pin", v, ""})
	}
	for _, k := range c.Links {
		items = append(items, contactItem{"link", k.Label + ": " + displayURL(k.URL), k.URL})
	}

	// Measure first so the band fits its content.
	pdf.SetFont("Poppins", "B", 19)
	nameLines := pdf.SplitText(text(c.Contact.Name), textW)
	pdf.SetFont("Poppins", "", 10.5)
	posLines := pdf.SplitText(text(doc.TargetPosition), textW)
	const nameLH, posLH, itemLH = 8.0, 5.2, 5.0
	textH := float64(len(nameLines))*nameLH + float64(len(posLines))*posLH + 2.5 + float64(len(items))*itemLH
	inner := photoH
	if textH > inner {
		inner = textH
	}
	bandH := inner + 2*pad

	pdf.SetFillColor(navy[0], navy[1], navy[2])
	pdf.Rect(0, 0, pageW, bandH, "F")

	// Photo, centred vertically in the band.
	py := (bandH - photoH) / 2
	if len(photo) > 0 {
		pdf.ClipRoundedRect(margin, py, photoW, photoH, 2, false)
		opts := gofpdf.ImageOptions{ImageType: "JPG"}
		pdf.RegisterImageOptionsReader("photo", opts, bytes.NewReader(photo))
		pdf.ImageOptions("photo", margin, py, photoW, photoH, false, opts, 0, "")
		pdf.ClipEnd()
	} else {
		pdf.SetFillColor(slot[0], slot[1], slot[2])
		pdf.RoundedRect(margin, py, photoW, photoH, 2, "1234", "F")
	}

	y := pad + (inner-textH)/2
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Poppins", "B", 19)
	for _, line := range nameLines {
		pdf.SetXY(textX, y)
		pdf.CellFormat(textW, nameLH, line, "", 0, "L", false, 0, "")
		y += nameLH
	}
	pdf.SetTextColor(paleBlue[0], paleBlue[1], paleBlue[2])
	pdf.SetFont("Poppins", "", 10.5)
	for _, line := range posLines {
		pdf.SetXY(textX, y)
		pdf.CellFormat(textW, posLH, line, "", 0, "L", false, 0, "")
		y += posLH
	}
	y += 2.5
	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("Poppins", "", 9)
	const iconW = 5.0
	for _, it := range items {
		drawIcon(pdf, it.icon, textX, y+1)
		s := fitText(pdf, text(it.text), textW-iconW)
		pdf.SetXY(textX+iconW, y)
		pdf.CellFormat(textW-iconW, itemLH, s, "", 0, "L", false, 0, "")
		if it.link != "" {
			pdf.LinkString(textX, y, iconW+pdf.GetStringWidth(s), itemLH, it.link)
		}
		y += itemLH
	}
	pdf.SetXY(margin, bandH+6)
}

// fitText shortens s with an ellipsis so one contact stays on one line.
func fitText(pdf *gofpdf.Fpdf, s string, w float64) string {
	if pdf.GetStringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && pdf.GetStringWidth(string(r)+"…") > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// drawIcon draws a 3 mm white line icon with its top-left at (x, y).
func drawIcon(pdf *gofpdf.Fpdf, kind string, x, y float64) {
	pdf.SetDrawColor(255, 255, 255)
	pdf.SetFillColor(255, 255, 255)
	pdf.SetLineWidth(0.25)
	switch kind {
	case "mail":
		pdf.Rect(x, y+0.4, 3.2, 2.3, "D")
		pdf.Line(x, y+0.4, x+1.6, y+1.7)
		pdf.Line(x+1.6, y+1.7, x+3.2, y+0.4)
	case "phone":
		pdf.RoundedRect(x+0.7, y, 1.8, 3.1, 0.35, "1234", "D")
		pdf.Line(x+1.25, y+2.6, x+1.95, y+2.6)
	case "pin":
		pdf.Circle(x+1.6, y+1.1, 1.05, "D")
		pdf.Line(x+0.7, y+1.6, x+1.6, y+3.1)
		pdf.Line(x+2.5, y+1.6, x+1.6, y+3.1)
		pdf.Circle(x+1.6, y+1.1, 0.3, "F")
	default: // link: two chain links
		pdf.RoundedRect(x, y+0.8, 2.0, 1.2, 0.55, "1234", "D")
		pdf.RoundedRect(x+1.2, y+0.8, 2.0, 1.2, 0.55, "1234", "D")
	}
}
