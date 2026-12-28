package invoice

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func sample() Invoice {
	paid := time.Date(2026, 12, 28, 14, 54, 31, 0, time.UTC)
	return Invoice{
		TransactionID: "TRX-20261228-8G7T", CreatedAt: paid.Add(-6 * time.Second), PaidAt: paid,
		CustomerName: "Budi Santoso", CustomerEmail: "budi@example.com", PaymentMethod: "BCA Virtual Account",
		Items: []Line{
			{Name: "Upgrade Membership — Basic → Max", Detail: "Durasi 12 bulan", Amount: 480000},
			{Name: "Top up REXTRA Token", Detail: "Total 10 token", Amount: 9500},
		},
		Subtotal: 489500, Discount: 10000, Credit: 25000, AdminFee: 3500, Total: 458000,
	}
}

func TestInvoiceIsAPDFWithTheLogoAndTheSums(t *testing.T) {
	pdf, err := Render(sample())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("not a PDF: %q", pdf[:8])
	}
	if n := bytes.Count(pdf, []byte("/Subtype /Image")); n < 2 {
		t.Errorf("logo images = %d, want the REXTRA icon and wordmark", n)
	}
	for _, want := range []string{
		"FAKTUR", "TRX-20261228-8G7T", "LUNAS", "Budi Santoso", "budi@example.com", "BCA Virtual Account",
		"Durasi 12 bulan", "Rp480.000", "Rp9.500", "Rp489.500", "-Rp10.000", "-Rp25.000", "Rp3.500", "Rp458.000",
		"28 Des 2026, 21.54 WIB", "0813 3887 458",
		// → is not in the PDF core fonts.
		"Basic -> Max",
	} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("PDF has no %q", want)
		}
	}
}

func TestInvoiceLeavesOutEmptyCuts(t *testing.T) {
	inv := sample()
	inv.Discount, inv.Credit = 0, 0
	pdf, err := Render(inv)
	if err != nil {
		t.Fatal(err)
	}
	for _, no := range []string{"Diskon", "Kredit sisa paket"} {
		if strings.Contains(string(pdf), no) {
			t.Errorf("PDF shows %q with no amount", no)
		}
	}
}

func TestFileName(t *testing.T) {
	if got := FileName("TRX-20261228-8G7T"); got != "Faktur-REXTRA-TRX-20261228-8G7T.pdf" {
		t.Errorf("FileName = %q", got)
	}
}
