package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	mailer "rextra-backend/internal/pkg/email"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/invoice"
	"rextra-backend/internal/pkg/xendit"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Faktur transaksi (user's decision, 2026-12-28): a paid transaction has a
// PDF invoice with the REXTRA logo, downloaded or sent by email.

// invoiceLinkTTL is how long a download link works.
const invoiceLinkTTL = 10 * time.Minute

// SendInvoiceMail sends the invoice email; tests replace it.
var SendInvoiceMail = func(to, subject, body, fileName string, pdf []byte) error {
	return mailer.New().Attach(fileName, pdf).SetBodyRaw(body).Send(to, subject).Error
}

func (s *checkoutService) paidTransaction(ctx context.Context, userID uuid.UUID, transactionID string) (entity.PaymentTransactions, error) {
	trx, err := s.repo.GetTransactionByTransactionID(ctx, nil, transactionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return trx, myerror.RecordNotFound("transaksi")
		}
		return trx, myerror.DatabaseError(err)
	}
	if trx.UserID != userID {
		return trx, myerror.RecordNotFound("transaksi")
	}
	if trx.PaymentStatus != entity.PaymentStatusPaid {
		return trx, myerror.New("Faktur hanya tersedia untuk transaksi yang berhasil.", myerror.Error_InvalidRequest)
	}
	return trx, nil
}

func invoiceOf(trx entity.PaymentTransactions) invoice.Invoice {
	inv := invoice.Invoice{
		TransactionID: trx.TransactionID, CreatedAt: trx.CreatedAt, CustomerName: trx.UserName, CustomerEmail: trx.UserEmail,
		Subtotal: trx.SubtotalAmount, Discount: trx.DiscountAmount, Credit: trx.DurationCredit, AdminFee: trx.AdminFee, Total: trx.TotalAmount,
	}
	if trx.PaidAt != nil {
		inv.PaidAt = *trx.PaidAt
	} else {
		inv.PaidAt = trx.UpdatedAt
	}
	if trx.PaymentMethod != nil {
		inv.PaymentMethod = xendit.ChannelName(*trx.PaymentMethod)
	}
	var items []struct {
		Type, Name, Description string
		Price                   int64
	}
	_ = json.Unmarshal(trx.Items, &items)
	for _, it := range items {
		name, detail := it.Name, it.Description
		if it.Type == "membership" && trx.ChangeType == entity.ChangeTypeNewPurchase && !strings.Contains(name, "—") {
			name = "Membership Baru — " + name
		}
		if it.Type != "membership" {
			detail = "Total " + detail
		}
		inv.Items = append(inv.Items, invoice.Line{Name: name, Detail: detail, Amount: it.Price})
	}
	return inv
}

func (s *checkoutService) Invoice(ctx context.Context, userID uuid.UUID, transactionID string) ([]byte, string, error) {
	trx, err := s.paidTransaction(ctx, userID, transactionID)
	if err != nil {
		return nil, "", err
	}
	pdf, err := invoice.Render(invoiceOf(trx))
	if err != nil {
		return nil, "", myerror.New("faktur gagal dibuat", myerror.SystemError)
	}
	return pdf, invoice.FileName(trx.TransactionID), nil
}

func invoiceSignature(payload string) string {
	mac := hmac.New(sha256.New, []byte("invoice:"+os.Getenv("JWT_SECRET")))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// SignInvoiceToken signs "transaction|user|expiry" for a download link.
func SignInvoiceToken(transactionID string, userID uuid.UUID, expires time.Time) string {
	payload := transactionID + "|" + userID.String() + "|" + strconv.FormatInt(expires.Unix(), 10)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + invoiceSignature(payload)
}

func (s *checkoutService) InvoiceLink(ctx context.Context, userID uuid.UUID, transactionID string) (dto_response.InvoiceLinkResponse, error) {
	trx, err := s.paidTransaction(ctx, userID, transactionID)
	if err != nil {
		return dto_response.InvoiceLinkResponse{}, err
	}
	expires := time.Now().Add(invoiceLinkTTL)
	link := strings.TrimRight(os.Getenv("APP_URL"), "/") + "/checkout/invoice/download?token=" +
		url.QueryEscape(SignInvoiceToken(trx.TransactionID, userID, expires))
	return dto_response.InvoiceLinkResponse{URL: link, ExpiresAt: expires.UTC().Format(time.RFC3339)}, nil
}

func (s *checkoutService) InvoiceByToken(ctx context.Context, token string) ([]byte, string, error) {
	invalid := myerror.New("Tautan faktur tidak berlaku. Unduh ulang dari aplikasi.", myerror.Error_InvalidRequest)
	encoded, sig, ok := strings.Cut(token, ".")
	if !ok {
		return nil, "", invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, "", invalid
	}
	payload := string(raw)
	if !hmac.Equal([]byte(sig), []byte(invoiceSignature(payload))) {
		return nil, "", invalid
	}
	parts := strings.Split(payload, "|")
	if len(parts) != 3 {
		return nil, "", invalid
	}
	userID, err := uuid.Parse(parts[1])
	if err != nil {
		return nil, "", invalid
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return nil, "", invalid
	}
	return s.Invoice(ctx, userID, parts[0])
}

func (s *checkoutService) EmailInvoice(ctx context.Context, userID uuid.UUID, transactionID string) (string, error) {
	trx, err := s.paidTransaction(ctx, userID, transactionID)
	if err != nil {
		return "", err
	}
	user, err := s.userRepo.GetByID(ctx, nil, userID)
	if err != nil {
		return "", myerror.DatabaseError(err)
	}
	inv := invoiceOf(trx)
	pdf, err := invoice.Render(inv)
	if err != nil {
		return "", myerror.New("faktur gagal dibuat", myerror.SystemError)
	}
	rows := []mailer.Row{{Label: "Nomor transaksi", Value: trx.TransactionID}}
	for _, line := range inv.Items {
		rows = append(rows, mailer.Row{Label: "Pembelian", Value: line.Name})
	}
	rows = append(rows, mailer.Row{Label: "Total dibayar", Value: invoice.Rupiah(trx.TotalAmount)})
	mail := mailer.Mailer{}.SetPage(mailer.Page{
		Rexi: mailer.RexiDocument, Title: "Faktur pembayaranmu", Name: user.Fullname,
		Preview: "Terima kasih atas pembayaranmu.",
		Text:    []string{"Terima kasih atas pembayaranmu. Fakturnya terlampir di email ini dalam bentuk PDF."},
		Rows:    rows,
	})
	if mail.Error != nil {
		return "", myerror.New("Email faktur gagal dikirim. Coba lagi nanti.", myerror.SystemError_SendEmail)
	}
	if err := SendInvoiceMail(user.Email, "Faktur REXTRA "+trx.TransactionID, mail.Body, invoice.FileName(trx.TransactionID), pdf); err != nil {
		return "", myerror.New("Email faktur gagal dikirim. Coba lagi nanti.", myerror.SystemError_SendEmail)
	}
	return user.Email, nil
}
