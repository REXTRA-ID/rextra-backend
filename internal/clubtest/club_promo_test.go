package clubtest

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/pkg/xendit"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Kode promo (user's decisions, 2026-12-28): a promo cuts the part of the
// purchase its applies_to names, its quota is used only by a paid
// transaction, and the app lists the public promos that fit the purchase.

type promoOpt func(*entity.Discounts)

func newPromo(t *testing.T, db *gorm.DB, appliesTo entity.DiscountAppliesTo, kind entity.DiscountType, value float64, opts ...promoOpt) entity.Discounts {
	t.Helper()
	d := entity.NewDiscount("QA"+strings.ToUpper(strings.ReplaceAll(uuid.NewString()[:8], "-", "")), "Promo QA", kind, value, appliesTo, 0, false, "test")
	d.IsPublic = true
	for _, o := range opts {
		o(&d)
	}
	must(t, db.Create(&d).Error)
	t.Cleanup(func() {
		db.Where("discount_id = ?", d.ID).Delete(&entity.DiscountRedemption{})
		db.Unscoped().Delete(&d)
	})
	return d
}

func i64(v int64) *int64 { return &v }
func iptr(v int) *int    { return &v }

func basicMonthly(t *testing.T, db *gorm.DB) (entity.MembershipPlans, entity.PlanDuration) {
	p := plan(t, db, "Basic")
	return p, activeDurations(p)[1]
}

func calc(t *testing.T, db *gorm.DB, u entity.User, bundle *entity.TokenBundlePackage, code string) dto_response.CheckoutCalculateResponse {
	t.Helper()
	p, d := basicMonthly(t, db)
	req := dto_request.CheckoutCalculateRequest{PlanID: p.ID.String(), DurationID: d.ID.String(), PromoCode: &code}
	if bundle != nil {
		id := bundle.ID.String()
		req.TokenBundlePackageID = &id
	}
	res, err := topupService(db, &fakeXendit{}).Calculate(context.Background(), u.ID, req)
	must(t, err)
	return res
}

func TestPromoCutsOnlyThePartItAppliesTo(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	b10 := seedBundles(t, db)[10] // Rp9.500; Basic 1 bulan is Rp30.000
	for _, c := range []struct {
		to   entity.DiscountAppliesTo
		want int64
	}{{entity.DiscountAppliesToMembership, 3000}, {entity.DiscountAppliesToTokenTopup, 950}, {entity.DiscountAppliesToGlobal, 3950}} {
		d := newPromo(t, db, c.to, entity.DiscountTypePercentage, 10)
		res := calc(t, db, u, &b10, strings.ToLower(d.Code)) // codes are not case sensitive
		if !res.PromoApplied || res.DiscountAmount != c.want || res.TotalAmount != 39500-c.want {
			t.Errorf("%s: discount %d total %d applied %v (%s), want %d", c.to, res.DiscountAmount, res.TotalAmount, res.PromoApplied, res.PromoErrMsg, c.want)
		}
	}
}

func TestPromoExplainsWhyItDoesNotApply(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	past := time.Now().Add(-time.Hour)
	maxOnly, _ := json.Marshal([]string{"Max"})
	cases := []struct {
		name string
		code string
		want string
	}{
		{"unknown", "TIDAKADA", "Kode promo tidak valid. Periksa kembali dan coba lagi."},
		{"other plan", newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.MembershipPlanTargets = maxOnly }).Code,
			"Kode ini hanya berlaku untuk Max Plan."},
		{"minimum", newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.MinPurchaseAmount = i64(100000) }).Code,
			"Minimal pembelian Rp100.000."},
		{"ended", newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.EndsAt = &past }).Code,
			"Kode promo ini sudah berakhir."},
		{"tokens only", newPromo(t, db, entity.DiscountAppliesToTokenTopup, entity.DiscountTypeFixed, 5000).Code,
			"Kode ini hanya berlaku untuk top up token."},
		{"inactive", newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.Status = entity.DiscountStatusInactive }).Code,
			"Kode promo tidak valid. Periksa kembali dan coba lagi."},
	}
	for _, c := range cases {
		res := calc(t, db, u, nil, c.code)
		if res.PromoApplied || res.DiscountAmount != 0 || res.PromoErrMsg != c.want {
			t.Errorf("%s: applied %v discount %d msg %q, want %q", c.name, res.PromoApplied, res.DiscountAmount, res.PromoErrMsg, c.want)
		}
	}

	// A membership promo is refused on a token purchase.
	d := newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000)
	_, err := buyTokens(t, db, &fakeXendit{}, u, dto_request.TokenTopupRequest{TokenAmount: 30, PromoCode: &d.Code})
	if err == nil || !strings.Contains(err.Error(), "Kode ini tidak berlaku untuk top up token.") {
		t.Errorf("membership promo on tokens: %v", err)
	}
}

func initiateBasic(t *testing.T, db *gorm.DB, x *fakeXendit, u entity.User, code string) (string, error) {
	t.Helper()
	p, d := basicMonthly(t, db)
	res, err := topupService(db, x).Initiate(context.Background(), u.ID, dto_request.CheckoutInitiateRequest{
		PlanID: p.ID.String(), DurationID: d.ID.String(), PromoCode: &code, PaymentMethod: "QRIS"})
	return res.TransactionID, err
}

func redemptions(t *testing.T, db *gorm.DB, d entity.Discounts) ([]entity.DiscountRedemption, int) {
	t.Helper()
	var rs []entity.DiscountRedemption
	must(t, db.Where("discount_id = ?", d.ID).Find(&rs).Error)
	var fresh entity.Discounts
	must(t, db.First(&fresh, "id = ?", d.ID).Error)
	return rs, fresh.CurrentRedemptions
}

func TestPromoQuotaIsUsedOnlyByAPaidTransaction(t *testing.T) {
	db := setup(t)
	d := newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.MaxTotalRedemptions = iptr(1) })
	x := &fakeXendit{status: xendit.StatusRequiresAction}
	u := newUser(t, db)

	id, err := initiateBasic(t, db, x, u, d.Code)
	must(t, err)
	if trx := trxByID(t, db, id); trx.DiscountAmount != 5000 || trx.TotalAmount != 25000+3500 {
		t.Fatalf("transaction = discount %d total %d", trx.DiscountAmount, trx.TotalAmount)
	}
	if rs, n := redemptions(t, db, d); len(rs) != 0 || n != 0 {
		t.Fatalf("pending transaction used the quota: %d rows, count %d", len(rs), n)
	}

	// Cancelled: the quota is still free, so the code works again.
	must(t, topupService(db, x).Cancel(context.Background(), u.ID, id, dto_request.CheckoutCancelRequest{CancelReason: "BUDGET"}))
	id, err = initiateBasic(t, db, x, u, d.Code)
	must(t, err)

	// Paid: one redemption with what was cut.
	t.Setenv("APP_MODE", "development")
	must(t, newPaymentService(db).SimulatePayment(context.Background(), id))
	rs, n := redemptions(t, db, d)
	if len(rs) != 1 || n != 1 || rs[0].UserID != u.ID || rs[0].TransactionID != id || rs[0].DiscountAmount != 5000 ||
		rs[0].SubtotalAmount != 30000 || rs[0].AppliesToType != "MEMBERSHIP" {
		t.Fatalf("redemptions = %+v, count %d", rs, n)
	}

	// The quota is gone for everyone else.
	other := newUser(t, db)
	if _, err := initiateBasic(t, db, x, other, d.Code); err == nil || !strings.Contains(err.Error(), "Kuota kode promo ini sudah habis.") {
		t.Errorf("exhausted promo: %v", err)
	}
}

func TestPromoPerUserLimit(t *testing.T) {
	db := setup(t)
	d := newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.MaxRedemptionsPerUser = iptr(1) })
	u := newUser(t, db)
	id, err := initiateBasic(t, db, &fakeXendit{}, u, d.Code)
	must(t, err)
	t.Setenv("APP_MODE", "development")
	must(t, newPaymentService(db).SimulatePayment(context.Background(), id))

	if res := calc(t, db, u, nil, d.Code); res.PromoApplied || res.PromoErrMsg != "Kamu sudah memakai kode promo ini." {
		t.Errorf("second use: applied %v %q", res.PromoApplied, res.PromoErrMsg)
	}
	if res := calc(t, db, newUser(t, db), nil, d.Code); !res.PromoApplied {
		t.Errorf("another user: %q", res.PromoErrMsg)
	}
}

// Points and the period value count only what the plan itself cost.
func TestGlobalPromoSplitsBetweenPlanAndTokens(t *testing.T) {
	db := setup(t)
	b10 := seedBundles(t, db)[10]
	d := newPromo(t, db, entity.DiscountAppliesToGlobal, entity.DiscountTypePercentage, 10)
	u := newUser(t, db)
	p, dur := basicMonthly(t, db)
	bid := b10.ID.String()
	res, err := topupService(db, &fakeXendit{}).Initiate(context.Background(), u.ID, dto_request.CheckoutInitiateRequest{
		PlanID: p.ID.String(), DurationID: dur.ID.String(), PromoCode: &d.Code, TokenBundlePackageID: &bid, PaymentMethod: "QRIS"})
	must(t, err)
	t.Setenv("APP_MODE", "development")
	must(t, newPaymentService(db).SimulatePayment(context.Background(), res.TransactionID))

	var cycle entity.SubscriptionCycle
	must(t, db.Where("transaction_id = ?", res.TransactionID).First(&cycle).Error)
	if cycle.Value != 27000 {
		t.Errorf("period value = %d, want 27.000 (plan Rp30.000 minus its 10%%)", cycle.Value)
	}
}

func TestTokenTopupTakesATokenPromo(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	d := newPromo(t, db, entity.DiscountAppliesToTokenTopup, entity.DiscountTypeFixed, 5000)
	svc := topupService(db, &fakeXendit{})

	q, err := svc.CalculateTopup(context.Background(), u.ID, dto_request.TokenTopupCalculateRequest{TokenAmount: 30, PromoCode: &d.Code})
	must(t, err)
	if q.TokenPrice != 27000 || q.DiscountAmount != 5000 || q.AdminFee != 3500 || q.TotalAmount != 25500 || !q.PromoApplied {
		t.Fatalf("quote = %+v", q)
	}
	bad := "TIDAKADA"
	if q, _ := svc.CalculateTopup(context.Background(), u.ID, dto_request.TokenTopupCalculateRequest{TokenAmount: 30, PromoCode: &bad}); q.PromoApplied || q.TotalAmount != 30500 || q.PromoErrMsg == "" {
		t.Errorf("bad code quote = %+v", q)
	}

	x := &fakeXendit{status: xendit.StatusRequiresAction}
	id, err := buyTokens(t, db, x, u, dto_request.TokenTopupRequest{TokenAmount: 30, PromoCode: &d.Code})
	must(t, err)
	if x.created[0].Amount != 25500 {
		t.Fatalf("xendit amount = %d, want Rp25.500", x.created[0].Amount)
	}
	t.Setenv("APP_MODE", "development")
	must(t, newPaymentService(db).SimulatePayment(context.Background(), id))
	var top entity.TopupTransaction
	must(t, db.Where("invoice_id = ?", id).First(&top).Error)
	if top.TotalPriceRp != 22000 || top.TokenAmount != 30 {
		t.Errorf("topup record = Rp%d for %d tokens, want Rp22.000 for 30", top.TotalPriceRp, top.TokenAmount)
	}
	if rs, n := redemptions(t, db, d); len(rs) != 1 || n != 1 || rs[0].AppliesToType != "TOKEN_TOPUP" {
		t.Errorf("redemptions = %+v count %d", rs, n)
	}
}

func TestPromoListShowsPublicPromosForThePurchase(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	// Only this test's promos count here.
	var hidden []uuid.UUID
	must(t, db.Model(&entity.Discounts{}).Where("is_public = true AND code NOT LIKE 'QA%'").Pluck("id", &hidden).Error)
	if len(hidden) > 0 {
		must(t, db.Model(&entity.Discounts{}).Where("id IN ?", hidden).Update("is_public", false).Error)
		t.Cleanup(func() { db.Model(&entity.Discounts{}).Where("id IN ?", hidden).Update("is_public", true) })
	}

	club := newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypePercentage, 10, func(d *entity.Discounts) { d.MaxTotalRedemptions = iptr(100) })
	token := newPromo(t, db, entity.DiscountAppliesToTokenTopup, entity.DiscountTypeFixed, 10000)
	private := newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.IsPublic = false })
	past := time.Now().Add(-time.Hour)
	ended := newPromo(t, db, entity.DiscountAppliesToMembership, entity.DiscountTypeFixed, 5000, func(d *entity.Discounts) { d.EndsAt = &past })

	p, dur := basicMonthly(t, db)
	svc := topupService(db, &fakeXendit{})
	list, err := svc.ListPromos(context.Background(), u.ID, dto_request.PromoListRequest{PlanID: p.ID.String(), DurationID: dur.ID.String()})
	must(t, err)
	got := map[string]dto_response.PromoInfo{}
	for _, it := range list {
		if strings.HasPrefix(it.Code, "QA") {
			got[it.Code] = it
		}
	}
	if _, ok := got[private.Code]; ok {
		t.Error("private promo listed")
	}
	if _, ok := got[ended.Code]; ok {
		t.Error("ended promo listed")
	}
	c, ok := got[club.Code]
	if !ok || !c.Eligible || c.DiscountAmount != 3000 || c.Remaining == nil || *c.Remaining != 100 || c.AppliesTo != "MEMBERSHIP" {
		t.Errorf("club promo = %+v", c)
	}
	k, ok := got[token.Code]
	if !ok || k.Eligible || k.Reason != "Kode ini hanya berlaku untuk top up token." || k.Remaining != nil {
		t.Errorf("token promo = %+v", k)
	}

	prep, err := svc.Prepare(context.Background(), u.ID, dto_request.CheckoutPrepareRequest{PlanID: p.ID.String(), ChangeType: "PEMBELIAN_BARU"})
	must(t, err)
	if prep.EligibleVoucherCount != 1 {
		t.Errorf("eligible voucher count = %d, want 1", prep.EligibleVoucherCount)
	}

	// On the token page the same list marks the token promo usable.
	list, err = svc.ListPromos(context.Background(), u.ID, dto_request.PromoListRequest{TokenAmount: 30})
	must(t, err)
	for _, it := range list {
		if it.Code == token.Code && (!it.Eligible || it.DiscountAmount != 10000) {
			t.Errorf("token promo on token page = %+v", it)
		}
		if it.Code == club.Code && it.Eligible {
			t.Errorf("club promo usable on token page")
		}
	}
}
