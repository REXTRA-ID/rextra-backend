package clubtest

import (
	"context"
	"testing"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
)

func TestPaymentAfterTheAccountIsGone(t *testing.T) {
	db := setup(t)
	t.Setenv("XENDIT_WEBHOOK_TOKEN", "token-uji")
	p := plan(t, db, "Basic")
	month := activeDurations(p)[1]
	method, id, gone := "QRIS", "TRX-"+uuid.NewString(), uuid.New()
	must(t, db.Create(&entity.PaymentTransactions{
		TransactionID: id, UserID: gone, ChangeType: entity.ChangeTypeNewPurchase, ToPlan: "Basic", ToDurationMonths: 1,
		PlanID: &p.ID, DurationID: &month.ID, SubtotalAmount: 10000, TotalAmount: 10000, PaymentMethod: &method, MerchantRef: id,
		PaymentStatus: entity.PaymentStatusCanceled, PaymentExternalID: "pr-" + id,
	}).Error)
	hook := []byte(`{"event":"payment.capture","data":{"payment_request_id":"pr-` + id + `","reference_id":"` + id + `","status":"SUCCEEDED","request_amount":10000,"currency":"IDR"}}`)
	for range 2 { // Xendit may send it twice
		must(t, newPaymentService(db).HandleXenditWebhook(context.Background(), "token-uji", hook))
	}
	got := trxByID(t, db, id)
	if got.PaymentStatus != entity.PaymentStatusPaid || got.CancelNote == nil {
		t.Fatalf("status %s, note %v: want paid with a note", got.PaymentStatus, got.CancelNote)
	}
	if len(got.PaymentCallbackData) > 0 {
		t.Errorf("the payer's data came back: %s", got.PaymentCallbackData)
	}
	for _, table := range []string{"memberships", "token_wallet"} {
		var n int64
		must(t, db.Table(table).Where("user_id = ?", gone).Count(&n).Error)
		if n != 0 {
			t.Errorf("%s: %d rows for a deleted account", table, n)
		}
	}
}

func TestExpiryAfterTheAccountIsGoneStoresNoPayer(t *testing.T) {
	db := setup(t)
	t.Setenv("XENDIT_WEBHOOK_TOKEN", "token-uji")
	method, id := "QRIS", "TRX-"+uuid.NewString()
	must(t, db.Create(&entity.PaymentTransactions{
		TransactionID: id, UserID: uuid.New(), ChangeType: entity.ChangeTypeNewPurchase, ToPlan: "Basic", ToDurationMonths: 1,
		TotalAmount: 10000, PaymentMethod: &method, PaymentStatus: entity.PaymentStatusPending, PaymentExternalID: "pr-" + id,
	}).Error)
	hook := []byte(`{"event":"payment_request.expiry","data":{"payment_request_id":"pr-` + id + `","reference_id":"` + id + `","status":"EXPIRED"}}`)
	must(t, newPaymentService(db).HandleXenditWebhook(context.Background(), "token-uji", hook))
	if got := trxByID(t, db, id); got.PaymentStatus != entity.PaymentStatusExpired || len(got.PaymentCallbackData) > 0 {
		t.Fatalf("status %s, data %s", got.PaymentStatus, got.PaymentCallbackData)
	}
}
