// Package clubtest exercises the Rextra Club paid plans end to end against a
// real database: migrations, seed pricing, the plan catalog and activation
// after a successful payment.
package clubtest

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/db/seeder/seeds"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	checkoutRepo "rextra-backend/internal/modules/checkout/repository"
	membershipRepo "rextra-backend/internal/modules/membership/repository"
	membershipSvc "rextra-backend/internal/modules/membership/service"
	payrepo "rextra-backend/internal/modules/payment/repository"
	paysvc "rextra-backend/internal/modules/payment/service"
	poinRepo "rextra-backend/internal/modules/poin/repository"
	discountRepo "rextra-backend/internal/modules/promo/repository"
	subCycleRepo "rextra-backend/internal/modules/subscription/repository"
	tokenRepo "rextra-backend/internal/modules/token/repository"
	entitlementRepo "rextra-backend/internal/modules/user_entitlement/repository"
	"rextra-backend/internal/pkg/xendit"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setup(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	// Seeders read their JSON relative to the repository root.
	_, file, _, _ := runtime.Caller(0)
	wd, _ := os.Getwd()
	if err := os.Chdir(filepath.Join(filepath.Dir(file), "..", "..")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	if err := migrations.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := seeds.SeederMembershipPlan(db); err != nil {
		t.Fatalf("seed plans: %v", err)
	}
	if err := seeds.SeedPlanDurations(db); err != nil {
		t.Fatalf("seed durations: %v", err)
	}
	return db
}

func plan(t *testing.T, db *gorm.DB, name string) entity.MembershipPlans {
	t.Helper()
	var p entity.MembershipPlans
	if err := db.Preload("PlanDurations").Where("plan_name = ?", name).First(&p).Error; err != nil {
		t.Fatalf("plan %s: %v", name, err)
	}
	return p
}

func activeDurations(p entity.MembershipPlans) map[int]entity.PlanDuration {
	out := map[int]entity.PlanDuration{}
	for _, d := range p.PlanDurations {
		if d.IsActive {
			out[d.DurationMonths] = d
		}
	}
	return out
}

func TestOldProPlanIsRenamedToPlus(t *testing.T) {
	db := setup(t)
	// Put the database back in the shape of an install that still says Pro.
	plus := plan(t, db, "Plus")
	if err := db.Exec(`UPDATE membership_plans SET plan_name = 'Pro' WHERE id = ?`, plus.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := seeds.SeederMembershipPlan(db); err != nil {
		t.Fatal(err)
	}
	var pro int64
	db.Model(&entity.MembershipPlans{}).Where("plan_name = 'Pro'").Count(&pro)
	if pro != 0 {
		t.Fatalf("Pro rows left: %d", pro)
	}
	if got := plan(t, db, "Plus"); got.ID != plus.ID {
		t.Fatalf("Plus is a new row %s, want the renamed %s", got.ID, plus.ID)
	}
}

func TestSeededClubPricesFollowTheSlide(t *testing.T) {
	db := setup(t)
	want := []struct {
		name           string
		month, year    int64
		tokensPerMonth int
	}{
		{"Basic", 30000, 180000, 3},
		{"Plus", 45000, 300000, 5},
		{"Max", 75000, 480000, 10},
	}
	for _, w := range want {
		p := plan(t, db, w.name)
		if p.BasePrice1M != w.month || p.BaseToken1M != w.tokensPerMonth {
			t.Errorf("%s base = Rp%d/%d token, want Rp%d/%d", w.name, p.BasePrice1M, p.BaseToken1M, w.month, w.tokensPerMonth)
		}
		if p.TierLabel != "REXTRA CLUB" {
			t.Errorf("%s tier label = %q", w.name, p.TierLabel)
		}
		d := activeDurations(p)
		if len(d) != 2 {
			t.Fatalf("%s active durations = %v, want only 1 and 12 months", w.name, keys(d))
		}
		if d[1].FinalPrice != w.month || d[1].TokenAmount != w.tokensPerMonth {
			t.Errorf("%s 1 bulan = Rp%d/%d token", w.name, d[1].FinalPrice, d[1].TokenAmount)
		}
		if d[12].FinalPrice != w.year || d[12].TokenAmount != w.tokensPerMonth*12 {
			t.Errorf("%s 12 bulan = Rp%d/%d token", w.name, d[12].FinalPrice, d[12].TokenAmount)
		}
		// Purchase reward: 1 poin per Rp1.000 of the price paid.
		for m, price := range map[int]int64{1: w.month, 12: w.year} {
			if !d[m].PointsActive || int64(d[m].PointsValue) != price/1000 {
				t.Errorf("%s %d bulan poin = %v/%d, want %d", w.name, m, d[m].PointsActive, d[m].PointsValue, price/1000)
			}
		}
	}
	if d := activeDurations(plan(t, db, "Standard")); len(d) != 0 {
		t.Errorf("Standard is free and has no durations, got %v", keys(d))
	}
	if d := activeDurations(plan(t, db, "Starter")); len(d) != 1 || d[1].FinalPrice != 0 || d[1].PointsActive || d[1].PointsValue != 0 {
		t.Errorf("Starter keeps only a free 1-month duration, got %+v", d)
	}
}

func keys(m map[int]entity.PlanDuration) []int {
	var out []int
	for k := range m {
		out = append(out, k)
	}
	return out
}

func newUser(t *testing.T, db *gorm.DB) entity.User {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji Club", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCatalogListsPaidPlansWithMonthlyAndYearlyPrices(t *testing.T) {
	db := setup(t)
	svc := membershipSvc.NewMembershipPlanService(
		membershipRepo.NewMembershipPlanRepository(db),
		membershipRepo.NewUserMembershipRepository(db),
		entitlementRepo.NewUserEntitlementRepository(db),
	)
	u := newUser(t, db)
	res, err := svc.GetCatalog(context.Background(), u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range res.Plans {
		names = append(names, p.PlanName)
	}
	if len(names) != 3 || names[0] != "Basic" || names[1] != "Plus" || names[2] != "Max" {
		t.Fatalf("plans = %v, want [Basic Plus Max]", names)
	}
	plus := res.Plans[1]
	if len(plus.Durations) != 2 {
		t.Fatalf("Plus durations = %+v", plus.Durations)
	}
	m, y := plus.Durations[0], plus.Durations[1]
	if m.DurationMonths != 1 || m.FinalPrice != 45000 || m.TokenAmount != 5 || m.ID == "" {
		t.Errorf("monthly = %+v", m)
	}
	if y.DurationMonths != 12 || y.FinalPrice != 300000 || y.TokenAmount != 60 || y.PricePerMonth != 25000 {
		t.Errorf("yearly = %+v", y)
	}
	if plus.CTA.ChangeType != "PEMBELIAN_BARU" {
		t.Errorf("new user CTA = %+v", plus.CTA)
	}
}

func newPaymentService(db *gorm.DB) paysvc.PaymentTransactionService {
	return newPaymentServiceWith(db, nil)
}

func newPaymentServiceWith(db *gorm.DB, client xendit.Client) paysvc.PaymentTransactionService {
	redemption := discountRepo.NewDiscountRedemptionRepository(db)
	return paysvc.NewPaymentTransactionService(
		payrepo.NewPaymentTransactionRepository(db),
		membershipRepo.NewUserMembershipRepository(db),
		membershipRepo.NewMembershipPlanRepository(db),
		membershipRepo.NewPlanDurationRepository(db),
		subCycleRepo.NewSubscriptionCycleRepository(db),
		discountRepo.NewDiscountRepository(db),
		redemption,
		redemption,
		tokenRepo.NewTokenLedgerRepository(db),
		tokenRepo.NewTopupTransactionRepository(db),
		tokenRepo.NewTokenWalletRepository(db),
		poinRepo.NewPoinTransactionsRepository(db),
		membershipRepo.NewDurationAccessMappingRepository(db),
		membershipRepo.NewUserEntitlementQuotaRepository(db),
		client,
		db,
	)
}

func TestPaidYearlyPlusActivatesMembershipAndTokens(t *testing.T) {
	db := setup(t)
	t.Setenv("APP_MODE", "development")
	u := newUser(t, db)
	// Real accounts already hold a Standard row before their first purchase.
	standard := plan(t, db, "Standard")
	if err := db.Create(&entity.Memberships{UserID: u.ID, PlanName: entity.PlanNameStandard, PlanID: &standard.ID, IsActive: true}).Error; err != nil {
		t.Fatal(err)
	}
	p := plan(t, db, "Plus")
	year := activeDurations(p)[12]
	method := "QRIS"
	id := "TRX-" + uuid.NewString()
	trx := entity.PaymentTransactions{
		TransactionID: id, UserID: u.ID, ChangeType: entity.ChangeTypeNewPurchase, ToPlan: "Plus", ToDurationMonths: 12,
		PlanID: &p.ID, DurationID: &year.ID, SubtotalAmount: year.FinalPrice, TotalAmount: year.FinalPrice,
		PaymentMethod: &method, MerchantRef: id, PaymentStatus: entity.PaymentStatusPending,
	}
	if err := db.Create(&trx).Error; err != nil {
		t.Fatal(err)
	}

	if err := newPaymentService(db).SimulatePayment(context.Background(), id); err != nil {
		t.Fatalf("paid flow: %v", err)
	}

	var m entity.Memberships
	if err := db.Where("user_id = ?", u.ID).First(&m).Error; err != nil {
		t.Fatal(err)
	}
	if m.PlanName != "Plus" || !m.IsActive || m.PaidCycleCount != 1 || m.ExpiredAt == nil {
		t.Fatalf("membership = %s active=%v cycles=%d", m.PlanName, m.IsActive, m.PaidCycleCount)
	}
	if m.PlanID == nil || *m.PlanID != p.ID || m.DurationID == nil || *m.DurationID != year.ID {
		t.Errorf("membership points at plan %v duration %v, want Plus %v / %v", m.PlanID, m.DurationID, p.ID, year.ID)
	}
	if want := time.Now().AddDate(1, 0, 0); m.ExpiredAt.Sub(want).Abs() > time.Hour {
		t.Errorf("expires %v, want about %v", m.ExpiredAt, want)
	}
	var wallet entity.TokenWallet
	db.Where("user_id = ?", u.ID).First(&wallet)
	if wallet.Balance != 60 {
		t.Errorf("wallet = %d token, want 60", wallet.Balance)
	}
	var cycles int64
	db.Table("subscription_cycles").Where("membership_id = ?", m.ID).Count(&cycles)
	if cycles != 1 {
		t.Errorf("subscription cycles = %d, want 1", cycles)
	}
	if m.CurrentPoinBalance != 300 {
		t.Errorf("poin = %d, want 300 (Rp300.000 / Rp1.000)", m.CurrentPoinBalance)
	}
	var poinRows int64
	db.Table("poin_transactions").Where("user_id = ?", u.ID).Count(&poinRows)
	if poinRows != 1 {
		t.Errorf("poin transactions = %d, want 1", poinRows)
	}
}

func TestSimulatedPaymentIsRefusedOutsideDevelopment(t *testing.T) {
	db := setup(t)
	t.Setenv("APP_MODE", "production")
	u := newUser(t, db)
	p := plan(t, db, "Basic")
	month := activeDurations(p)[1]
	id := "TRX-" + uuid.NewString()
	trx := entity.PaymentTransactions{
		TransactionID: id, UserID: u.ID, ChangeType: entity.ChangeTypeNewPurchase, ToPlan: "Basic", ToDurationMonths: 1,
		PlanID: &p.ID, DurationID: &month.ID, TotalAmount: month.FinalPrice, MerchantRef: id, PaymentStatus: entity.PaymentStatusPending,
	}
	if err := db.Create(&trx).Error; err != nil {
		t.Fatal(err)
	}
	if err := newPaymentService(db).SimulatePayment(context.Background(), id); err == nil {
		t.Fatal("simulated payment accepted in production")
	}
	var got entity.PaymentTransactions
	db.Where("transaction_id = ?", id).First(&got)
	if got.PaymentStatus != entity.PaymentStatusPending {
		t.Errorf("status = %s, want still pending", got.PaymentStatus)
	}
}

func TestExpiredPendingTransactionDoesNotBlockCheckout(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	p := plan(t, db, "Basic")
	month := activeDurations(p)[1]
	past := time.Now().Add(-time.Hour)
	id := "TRX-" + uuid.NewString()
	trx := entity.PaymentTransactions{
		TransactionID: id, UserID: u.ID, ChangeType: entity.ChangeTypeNewPurchase, ToPlan: "Basic", ToDurationMonths: 1,
		PlanID: &p.ID, DurationID: &month.ID, TotalAmount: month.FinalPrice, MerchantRef: id,
		PaymentStatus: entity.PaymentStatusPending, ExpiresAt: &past,
	}
	if err := db.Create(&trx).Error; err != nil {
		t.Fatal(err)
	}
	repo := checkoutRepo.NewCheckoutRepository(db)
	if got, err := repo.GetPendingTransactionByUserID(context.Background(), nil, u.ID); err == nil {
		t.Fatalf("expired invoice %s still counts as pending", got.TransactionID)
	}
}

// Cancelling only closes the invoice on our side, and Xendit may still take
// the money: a capture webhook then activates the plan, once.
func TestXenditCaptureActivatesCancelledInvoiceOnce(t *testing.T) {
	db := setup(t)
	t.Setenv("XENDIT_WEBHOOK_TOKEN", "token-uji")
	u := newUser(t, db)
	p := plan(t, db, "Basic")
	month := activeDurations(p)[1]
	method := "QRIS"
	id := "TRX-" + uuid.NewString()
	trx := entity.PaymentTransactions{
		TransactionID: id, UserID: u.ID, ChangeType: entity.ChangeTypeNewPurchase, ToPlan: "Basic", ToDurationMonths: 1,
		PlanID: &p.ID, DurationID: &month.ID, SubtotalAmount: month.FinalPrice, TotalAmount: month.FinalPrice, PaymentMethod: &method, MerchantRef: id,
		PaymentStatus: entity.PaymentStatusCanceled, PaymentExternalID: "pr-uji-" + id,
	}
	must(t, db.Create(&trx).Error)
	svc := newPaymentService(db)
	hook := func(amount int64, request string) []byte {
		return []byte(`{"event":"payment.capture","data":{"payment_request_id":"` + request + `","reference_id":"` + id +
			`","status":"SUCCEEDED","request_amount":` + strconv.FormatInt(amount, 10) + `,"currency":"IDR","captures":[{"capture_amount":` +
			strconv.FormatInt(amount, 10) + `,"capture_timestamp":"2026-12-27T10:00:00Z"}]}}`)
	}
	if err := svc.HandleXenditWebhook(context.Background(), "salah", hook(month.FinalPrice, trx.PaymentExternalID)); err == nil {
		t.Error("webhook with a wrong token accepted")
	}
	if err := svc.HandleXenditWebhook(context.Background(), "token-uji", hook(1000, trx.PaymentExternalID)); err == nil {
		t.Error("webhook with a different amount accepted")
	}
	_ = svc.HandleXenditWebhook(context.Background(), "token-uji", hook(month.FinalPrice, "pr-lain"))
	for i := 0; i < 2; i++ {
		if err := svc.HandleXenditWebhook(context.Background(), "token-uji", hook(month.FinalPrice, trx.PaymentExternalID)); err != nil {
			t.Fatalf("webhook %d: %v", i+1, err)
		}
	}
	var got entity.PaymentTransactions
	db.Where("transaction_id = ?", id).First(&got)
	if got.PaymentStatus != entity.PaymentStatusPaid {
		t.Fatalf("status = %s, want paid", got.PaymentStatus)
	}
	var m entity.Memberships
	db.Where("user_id = ?", u.ID).First(&m)
	if m.PlanName != "Basic" || m.PaidCycleCount != 1 {
		t.Fatalf("membership = %s cycles=%d, want Basic once", m.PlanName, m.PaidCycleCount)
	}
	var wallet entity.TokenWallet
	db.Where("user_id = ?", u.ID).First(&wallet)
	if wallet.Balance != 3 {
		t.Errorf("wallet = %d, want 3 (tokens granted once)", wallet.Balance)
	}
}

func TestWebhookIsRefusedWithoutConfiguredToken(t *testing.T) {
	db := setup(t)
	t.Setenv("XENDIT_WEBHOOK_TOKEN", "")
	if err := newPaymentService(db).HandleXenditWebhook(context.Background(), "", []byte(`{}`)); err == nil {
		t.Error("webhook accepted with no token configured")
	}
}

func endedBasic(t *testing.T, db *gorm.DB, ago time.Duration) entity.User {
	t.Helper()
	u := newUser(t, db)
	basic := plan(t, db, "Basic")
	past := time.Now().Add(-ago)
	months := 1
	must(t, db.Create(&entity.Memberships{UserID: u.ID, PlanName: entity.PlanNameBasic, PlanID: &basic.ID,
		IsActive: true, ExpiredAt: &past, DurationMonths: &months, PaidCycleCount: 1}).Error)
	return u
}

func catalog(t *testing.T, db *gorm.DB, u entity.User) dto_response.MembershipCatalogResponse {
	t.Helper()
	svc := membershipSvc.NewMembershipPlanService(
		membershipRepo.NewMembershipPlanRepository(db),
		membershipRepo.NewUserMembershipRepository(db),
		entitlementRepo.NewUserEntitlementRepository(db),
	)
	res, err := svc.GetCatalog(context.Background(), u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCatalogOffersRenewalDuringTheGraceWeek(t *testing.T) {
	db := setup(t)
	res := catalog(t, db, endedBasic(t, db, 2*24*time.Hour))
	if res.CurrentContext == nil || !strings.Contains(res.CurrentContext.Message, "Perpanjang sebelum") {
		t.Errorf("context = %+v, want the grace deadline", res.CurrentContext)
	}
	for _, p := range res.Plans {
		want := "PEMBELIAN_BARU"
		if p.PlanName == "Basic" {
			want = "RENEWAL"
		}
		if p.CTA.ChangeType != want {
			t.Errorf("%s CTA = %+v, want %s", p.PlanName, p.CTA, want)
		}
	}
}

func TestCatalogTreatsPlanPastTheGraceWeekAsNewPurchase(t *testing.T) {
	db := setup(t)
	res := catalog(t, db, endedBasic(t, db, 8*24*time.Hour))
	if res.CurrentContext != nil {
		t.Errorf("ended plan still described as current: %+v", res.CurrentContext)
	}
	for _, p := range res.Plans {
		if p.CTA.ChangeType != "PEMBELIAN_BARU" || p.CTA.IsCurrent {
			t.Errorf("%s CTA = %+v, want a new purchase", p.PlanName, p.CTA)
		}
	}
}

func TestRenewingInTheGraceWeekKeepsThePlan(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Basic", 1, entity.ChangeTypeNewPurchase, 0)
	age(t, db, u, 33)

	my, err := newMembershipService(db).GetMyMembership(context.Background(), u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if my.PlanName != "Basic" || my.GraceUntil == nil {
		t.Fatalf("membership in grace = %s, grace_until %v; want Basic with a deadline", my.PlanName, my.GraceUntil)
	}
	if q, _ := quote(t, db, u, "Basic", 1); q.ChangeType != entity.ChangeTypeRenewal || q.Credit != 0 {
		t.Errorf("quote Basic in grace = %+v, want a renewal without credit", q)
	}
	if q, _ := quote(t, db, u, "Plus", 1); q.ChangeType != entity.ChangeTypeNewPurchase {
		t.Errorf("quote Plus in grace = %+v, want a new purchase", q)
	}
	pay(t, db, u, "Basic", 1, entity.ChangeTypeRenewal, 0)
	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	if m.PlanName != entity.PlanNameBasic || m.ExpiredAt.Sub(time.Now().AddDate(0, 1, 0)).Abs() > time.Hour || m.PaidCycleCount != 2 {
		t.Errorf("after renewal: %s until %v, cycles %d", m.PlanName, m.ExpiredAt, m.PaidCycleCount)
	}
}

func TestPlanReturnsToStandardAfterTheGraceWeek(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Basic", 1, entity.ChangeTypeNewPurchase, 0)
	age(t, db, u, 39)
	my, err := newMembershipService(db).GetMyMembership(context.Background(), u.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if my.PlanName != "Standard" || my.GraceUntil != nil {
		t.Errorf("membership = %s (grace %v), want Standard", my.PlanName, my.GraceUntil)
	}
	if q, _ := quote(t, db, u, "Basic", 1); q.ChangeType != entity.ChangeTypeNewPurchase {
		t.Errorf("quote = %+v, want a new purchase", q)
	}
}
