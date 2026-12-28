package clubtest

import (
	"bytes"
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"rextra-backend/internal/entity"
	checkoutSvc "rextra-backend/internal/modules/checkout/service"

	"gorm.io/gorm"
)

// Faktur transaksi (user's decision, 2026-12-28): a paid transaction has a
// PDF invoice with the REXTRA logo, to download or to receive by email.

func paidTrx(t *testing.T, db *gorm.DB, u entity.User) entity.PaymentTransactions {
	t.Helper()
	trx := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0,
		`[{"type":"membership","name":"REXTRA Club Plus","description":"Durasi 1 bulan","price":45000}]`, entity.PaymentStatusPaid)
	paid := time.Now().UTC()
	method := "QRIS"
	must(t, db.Model(&trx).Updates(map[string]any{"paid_at": paid, "payment_method": method, "subtotal_amount": 45000,
		"admin_fee": 3500, "total_amount": 48500, "user_name": u.Fullname, "user_email": u.Email}).Error)
	return trx
}

func TestInvoiceOnlyForTheOwnersPaidTransaction(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	svc := topupService(db, &fakeXendit{})
	trx := paidTrx(t, db, u)

	pdf, name, err := svc.Invoice(context.Background(), u.ID, trx.TransactionID)
	must(t, err)
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte(trx.TransactionID)) || !bytes.Contains(pdf, []byte("Rp48.500")) {
		t.Fatalf("invoice is not this transaction's PDF")
	}
	if name != "Faktur-REXTRA-"+trx.TransactionID+".pdf" {
		t.Errorf("name = %q", name)
	}

	other := newUser(t, db)
	if _, _, err := svc.Invoice(context.Background(), other.ID, trx.TransactionID); err == nil {
		t.Error("another user got the invoice")
	}
	pending := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusPending)
	if _, _, err := svc.Invoice(context.Background(), u.ID, pending.TransactionID); err == nil || !strings.Contains(err.Error(), "berhasil") {
		t.Errorf("unpaid invoice: err = %v", err)
	}
}

// The app opens the invoice in the browser, which cannot send the login
// token: the link carries a short-lived signature instead.
func TestInvoiceLinkIsSignedAndExpires(t *testing.T) {
	db := setup(t)
	t.Setenv("JWT_SECRET", "rahasia-uji")
	t.Setenv("APP_URL", "http://api.uji/api/v1")
	u := newUser(t, db)
	svc := topupService(db, &fakeXendit{})
	trx := paidTrx(t, db, u)

	link, err := svc.InvoiceLink(context.Background(), u.ID, trx.TransactionID)
	must(t, err)
	parsed, err := url.Parse(link.URL)
	must(t, err)
	if parsed.Host != "api.uji" || parsed.Path != "/api/v1/checkout/invoice/download" {
		t.Fatalf("link = %s", link.URL)
	}
	token := parsed.Query().Get("token")
	pdf, _, err := svc.InvoiceByToken(context.Background(), token)
	must(t, err)
	if !bytes.Contains(pdf, []byte(trx.TransactionID)) {
		t.Fatal("link gave another PDF")
	}
	if _, _, err := svc.InvoiceByToken(context.Background(), token[:len(token)-2]+"xx"); err == nil {
		t.Error("tampered token accepted")
	}
	old := checkoutSvc.SignInvoiceToken(trx.TransactionID, u.ID, time.Now().Add(-time.Minute))
	if _, _, err := svc.InvoiceByToken(context.Background(), old); err == nil {
		t.Error("expired token accepted")
	}
	if _, err := svc.InvoiceLink(context.Background(), newUser(t, db).ID, trx.TransactionID); err == nil {
		t.Error("another user got a link")
	}
}

func TestInvoiceEmailGoesToTheAccountWithThePDF(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	svc := topupService(db, &fakeXendit{})
	trx := paidTrx(t, db, u)

	var to, subject, html, name string
	var attached []byte
	restore := checkoutSvc.SendInvoiceMail
	checkoutSvc.SendInvoiceMail = func(a, b, c, d string, e []byte) error {
		to, subject, html, name, attached = a, b, c, d, e
		return nil
	}
	t.Cleanup(func() { checkoutSvc.SendInvoiceMail = restore })

	sent, err := svc.EmailInvoice(context.Background(), u.ID, trx.TransactionID)
	must(t, err)
	if sent != u.Email || to != u.Email {
		t.Errorf("sent to %q / %q, want %q", sent, to, u.Email)
	}
	if !strings.Contains(subject, trx.TransactionID) || !strings.Contains(html, "Rp48.500") || !strings.Contains(html, "0813 3887 458") {
		t.Errorf("subject %q, html %q", subject, html)
	}
	if name != "Faktur-REXTRA-"+trx.TransactionID+".pdf" || !bytes.HasPrefix(attached, []byte("%PDF-")) {
		t.Errorf("attachment %q (%d bytes)", name, len(attached))
	}
}
