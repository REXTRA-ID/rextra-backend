package clubtest

import (
	"context"
	"errors"
	"sync"
	"testing"

	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
	checkout "rextra-backend/internal/modules/checkout"
	"rextra-backend/internal/pkg/xendit"

	"gorm.io/gorm"
)

// fakeXendit answers like the Payments API v3 without the network.
type fakeXendit struct {
	mu        sync.Mutex
	created   []xendit.CreateRequest
	createErr error
	status    string
	cancelled []string
}

func (f *fakeXendit) Configured() bool { return true }

func (f *fakeXendit) CreatePaymentRequest(_ context.Context, req xendit.CreateRequest) (xendit.PaymentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, req)
	if f.createErr != nil {
		return xendit.PaymentRequest{}, f.createErr
	}
	pr := xendit.PaymentRequest{ID: "pr-" + req.ReferenceID, ReferenceID: req.ReferenceID, Status: xendit.StatusRequiresAction,
		RequestAmount: float64(req.Amount), ChannelCode: req.Channel.Code,
		ChannelProperties: map[string]any{"expires_at": "2030-01-01T00:00:00Z"}}
	switch req.Channel.Kind {
	case xendit.KindVA:
		pr.Actions = []xendit.Action{{Type: "PRESENT_TO_CUSTOMER", Descriptor: "VIRTUAL_ACCOUNT_NUMBER", Value: "8808123456789"}}
	case xendit.KindQR:
		pr.Actions = []xendit.Action{{Type: "PRESENT_TO_CUSTOMER", Descriptor: "QR_STRING", Value: "00020101021226660014ID.CO.QRIS"}}
	case xendit.KindEWallet:
		if req.Channel.NeedsPhone() {
			break // OVO: the bill goes to the OVO app, no action to show
		}
		pr.Actions = []xendit.Action{{Type: "REDIRECT_CUSTOMER", Descriptor: "WEB_URL", Value: "https://ewallet.example/pay"}}
	}
	return pr, nil
}

func (f *fakeXendit) GetPaymentRequest(_ context.Context, id string) (xendit.PaymentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return xendit.PaymentRequest{ID: id, Status: f.status}, nil
}

func (f *fakeXendit) CancelPaymentRequest(_ context.Context, id string) (xendit.PaymentRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, id)
	return xendit.PaymentRequest{ID: id, Status: xendit.StatusCanceled}, nil
}

func (f *fakeXendit) SimulatePayment(context.Context, string, int64) error { return nil }

func initiate(t *testing.T, db *gorm.DB, x *fakeXendit, u entity.User, planName string, months int, method string) (string, error) {
	t.Helper()
	p := plan(t, db, planName)
	d := activeDurations(p)[months]
	svc := checkout.NewService(db, x, newPaymentServiceWith(db, x))
	res, err := svc.Initiate(context.Background(), u.ID, dto_request.CheckoutInitiateRequest{
		PlanID: p.ID.String(), DurationID: d.ID.String(), PaymentMethod: method,
	})
	return res.TransactionID, err
}

func initiateOVO(t *testing.T, db *gorm.DB, x *fakeXendit, u entity.User, phone *string) (string, error) {
	t.Helper()
	p := plan(t, db, "Basic")
	d := activeDurations(p)[1]
	svc := checkout.NewService(db, x, newPaymentServiceWith(db, x))
	res, err := svc.Initiate(context.Background(), u.ID, dto_request.CheckoutInitiateRequest{
		PlanID: p.ID.String(), DurationID: d.ID.String(), PaymentMethod: "OVO", PhoneNumber: phone,
	})
	return res.TransactionID, err
}

// OVO sends the bill to the OVO app of the number the user typed, so the
// number is required, and it reaches Xendit as +62.
func TestOVONeedsTheUsersMobileNumber(t *testing.T) {
	db := setup(t)
	x := &fakeXendit{}
	for _, phone := range []*string{nil, ptr(""), ptr("021555666")} {
		if _, err := initiateOVO(t, db, x, standardUser(t, db), phone); err == nil {
			t.Errorf("OVO with phone %v was accepted", phone)
		}
	}
	if len(x.created) != 0 {
		t.Fatalf("Xendit was asked %d times for an OVO bill without a valid number", len(x.created))
	}
	id, err := initiateOVO(t, db, x, standardUser(t, db), ptr("0812-3123-123"))
	if err != nil {
		t.Fatal(err)
	}
	if len(x.created) != 1 || x.created[0].MobileNumber != "+628123123123" || x.created[0].Channel.Code != "OVO" {
		t.Fatalf("xendit request = %+v", x.created)
	}
	if trx := trxByID(t, db, id); trx.PaymentStatus != entity.PaymentStatusPending || trx.TotalAmount != 33500 {
		t.Errorf("transaction = %+v", trx)
	}
}

func trxByID(t *testing.T, db *gorm.DB, id string) entity.PaymentTransactions {
	t.Helper()
	var trx entity.PaymentTransactions
	must(t, db.Where("transaction_id = ?", id).First(&trx).Error)
	return trx
}

func TestInitiateCreatesXenditRequestForTheChosenMethod(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	x := &fakeXendit{}
	id, err := initiate(t, db, x, u, "Plus", 12, "BRI_VIRTUAL_ACCOUNT")
	if err != nil {
		t.Fatal(err)
	}
	// The user pays the plan price plus the Rp3.500 admin fee.
	if len(x.created) != 1 || x.created[0].Amount != 303500 || x.created[0].ReferenceID != id || x.created[0].Channel.Code != "BRI_VIRTUAL_ACCOUNT" {
		t.Fatalf("xendit request = %+v", x.created)
	}
	trx := trxByID(t, db, id)
	if trx.PaymentStatus != entity.PaymentStatusPending || trx.PaymentProvider != entity.PaymentProviderXendit ||
		trx.PaymentExternalID != "pr-"+id || trx.PayCode == nil || *trx.PayCode != "8808123456789" || trx.AdminFee != 3500 || trx.TotalAmount != 303500 {
		t.Errorf("transaction = %+v", trx)
	}

	u2 := standardUser(t, db)
	id2, err := initiate(t, db, x, u2, "Basic", 1, "QRIS")
	if err != nil {
		t.Fatal(err)
	}
	if q := trxByID(t, db, id2).QrString; q == nil || *q == "" {
		t.Error("QRIS transaction has no QR string")
	}
	if _, err := initiate(t, db, x, standardUser(t, db), "Basic", 1, "LINKAJA"); err == nil {
		t.Error("a method that is not offered was accepted")
	}
}

func TestFailedXenditRequestIsRecordedAndDoesNotBlock(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	x := &fakeXendit{createErr: errors.New("CHANNEL_UNAVAILABLE")}
	if _, err := initiate(t, db, x, u, "Basic", 1, "DANA"); err == nil {
		t.Fatal("initiate succeeded although Xendit failed")
	}
	var trx entity.PaymentTransactions
	must(t, db.Where("user_id = ?", u.ID).First(&trx).Error)
	if trx.PaymentStatus != entity.PaymentStatusFailed {
		t.Errorf("status = %s, want failed", trx.PaymentStatus)
	}
	x.createErr = nil
	if _, err := initiate(t, db, x, u, "Basic", 1, "DANA"); err != nil {
		t.Errorf("retry after a failed request: %v", err)
	}
}

func TestStatusCheckSettlesPaymentMadeAtXendit(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	x := &fakeXendit{status: xendit.StatusRequiresAction}
	id, err := initiate(t, db, x, u, "Max", 1, "QRIS")
	if err != nil {
		t.Fatal(err)
	}
	svc := checkout.NewService(db, x, newPaymentServiceWith(db, x))
	res, _ := svc.GetTransaction(context.Background(), u.ID, id)
	if res.PaymentStatus != "pending" {
		t.Fatalf("status before paying = %s", res.PaymentStatus)
	}
	x.status = xendit.StatusSucceeded
	res, err = svc.GetTransaction(context.Background(), u.ID, id)
	if err != nil || res.PaymentStatus != "paid" {
		t.Fatalf("status after paying = %s (%v), want paid", res.PaymentStatus, err)
	}
	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	if m.PlanName != entity.PlanNameMax {
		t.Errorf("membership = %s, want Max", m.PlanName)
	}
}

func TestCancelAfterPaymentAtXenditActivatesInstead(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	x := &fakeXendit{status: xendit.StatusRequiresAction}
	id, err := initiate(t, db, x, u, "Basic", 1, "QRIS")
	if err != nil {
		t.Fatal(err)
	}
	svc := checkout.NewService(db, x, newPaymentServiceWith(db, x))
	x.status = xendit.StatusSucceeded
	if err := svc.Cancel(context.Background(), u.ID, id, dto_request.CheckoutCancelRequest{CancelReason: "NOT_NOW"}); err == nil {
		t.Error("cancelling a paid transaction succeeded")
	}
	if s := trxByID(t, db, id).PaymentStatus; s != entity.PaymentStatusPaid {
		t.Errorf("status = %s, want paid", s)
	}

	u2 := standardUser(t, db)
	x.status = xendit.StatusRequiresAction
	id2, _ := initiate(t, db, x, u2, "Basic", 1, "QRIS")
	must(t, svc.Cancel(context.Background(), u2.ID, id2, dto_request.CheckoutCancelRequest{CancelReason: "NOT_NOW"}))
	if len(x.cancelled) != 1 || x.cancelled[0] != "pr-"+id2 {
		t.Errorf("xendit cancel calls = %v", x.cancelled)
	}
}

func TestEveryChannelChargesTheAdminFee(t *testing.T) {
	db := setup(t)
	channels, err := checkout.NewService(db, &fakeXendit{}, nil).GetPaymentChannels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(channels) == 0 {
		t.Fatal("no channels")
	}
	for _, c := range channels {
		if c.AdminFee != 3500 {
			t.Errorf("%s admin fee = %d, want 3500", c.Code, c.AdminFee)
		}
		// The app asks for a mobile number only where Xendit needs one.
		if c.NeedsPhone != (c.Code == "OVO") {
			t.Errorf("%s needs_phone = %v", c.Code, c.NeedsPhone)
		}
	}
}

func TestInitiateWorksBeforeTheMembershipRowExists(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	x := &fakeXendit{}
	id, err := initiate(t, db, x, u, "Basic", 1, "QRIS")
	if err != nil {
		t.Fatal(err)
	}
	res, err := checkout.NewService(db, x, nil).Initiate(context.Background(), newUser(t, db).ID, dto_request.CheckoutInitiateRequest{
		PlanID: plan(t, db, "Basic").ID.String(), DurationID: activeDurations(plan(t, db, "Basic"))[1].ID.String(), PaymentMethod: "QRIS",
	})
	if err != nil || res.TotalAmount != 33500 {
		t.Errorf("initiate response total = %d (%v), want 33500 with the admin fee", res.TotalAmount, err)
	}
	trx := trxByID(t, db, id)
	if trx.MembershipID != nil || trx.TotalAmount != 33500 {
		t.Errorf("transaction membership %v total %d, want none and 33500", trx.MembershipID, trx.TotalAmount)
	}
	t.Setenv("APP_MODE", "development")
	must(t, newPaymentServiceWith(db, nil).SimulatePayment(context.Background(), id))
	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	if m.PlanName != entity.PlanNameBasic {
		t.Errorf("plan after paying = %s, want Basic", m.PlanName)
	}
}

func ptr[T any](v T) *T { return &v }
