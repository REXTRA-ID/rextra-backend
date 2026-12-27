package clubtest

import (
	"context"
	"errors"
	"testing"
	"time"

	"rextra-backend/internal/entity"
	checkoutSvc "rextra-backend/internal/modules/checkout/service"
	"rextra-backend/internal/modules/token/expiry"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// pay buys plan/months for the user through the real paid flow and returns
// the paid transaction.
func pay(t *testing.T, db *gorm.DB, u entity.User, planName string, months int, change entity.ChangeType, credit int64) entity.PaymentTransactions {
	t.Helper()
	t.Setenv("APP_MODE", "development")
	p := plan(t, db, planName)
	d := activeDurations(p)[months]
	method := "QRIS"
	id := "TRX-" + uuid.NewString()
	total := d.FinalPrice - credit
	trx := entity.PaymentTransactions{
		TransactionID: id, UserID: u.ID, ChangeType: change, ToPlan: planName, ToDurationMonths: months,
		PlanID: &p.ID, DurationID: &d.ID, SubtotalAmount: d.FinalPrice, DurationCredit: credit, TotalAmount: total,
		PaymentMethod: &method, MerchantRef: id, PaymentStatus: entity.PaymentStatusPending,
	}
	must(t, db.Create(&trx).Error)
	if err := newPaymentService(db).SimulatePayment(context.Background(), id); err != nil {
		t.Fatalf("pay %s %d: %v", planName, months, err)
	}
	return trx
}

// age moves the user's paid periods, membership and token grants back by
// the given number of days, as if that time had passed.
func age(t *testing.T, db *gorm.DB, u entity.User, days int) {
	t.Helper()
	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	must(t, db.Exec("UPDATE subscription_cycles SET start_date = start_date - make_interval(days => ?), end_date = end_date - make_interval(days => ?) WHERE membership_id = ?", days, days, m.ID).Error)
	must(t, db.Exec("UPDATE memberships SET started_at = started_at - make_interval(days => ?), expired_at = expired_at - make_interval(days => ?) WHERE id = ?", days, days, m.ID).Error)
	must(t, db.Exec("UPDATE token_grants SET granted_at = granted_at - make_interval(days => ?), expires_at = expires_at - make_interval(days => ?) WHERE user_id = ?", days, days, u.ID).Error)
}

func standardUser(t *testing.T, db *gorm.DB) entity.User {
	t.Helper()
	u := newUser(t, db)
	standard := plan(t, db, "Standard")
	must(t, db.Create(&entity.Memberships{UserID: u.ID, PlanName: entity.PlanNameStandard, PlanID: &standard.ID, IsActive: true}).Error)
	return u
}

func quote(t *testing.T, db *gorm.DB, u entity.User, planName string, months int) (checkoutSvc.ChangeQuote, error) {
	t.Helper()
	d := activeDurations(plan(t, db, planName))[months]
	return checkoutSvc.QuoteChange(context.Background(), db, u.ID, d, time.Now().UTC())
}

func near(got, want int64) bool { return got >= want-1 && got <= want+1 }

func TestUpgradeCreditIsTheUnusedShareOfWhatWasPaid(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Plus", 12, entity.ChangeTypeNewPurchase, 0)
	age(t, db, u, 73)

	q, err := quote(t, db, u, "Max", 12)
	if err != nil {
		t.Fatal(err)
	}
	if q.ChangeType != entity.ChangeTypeUpgrade {
		t.Errorf("change type = %s, want UPGRADE", q.ChangeType)
	}
	var c entity.SubscriptionCycle
	must(t, db.Joins("JOIN memberships m ON m.id = subscription_cycles.membership_id").Where("m.user_id = ?", u.ID).First(&c).Error)
	total := c.EndDate.Sub(c.StartDate).Seconds()
	left := c.EndDate.Sub(time.Now()).Seconds()
	want := int64(300000 * left / total)
	if !near(q.Credit, want) {
		t.Errorf("credit = %d, want about %d (300000 x unused share)", q.Credit, want)
	}
}

func TestCreditCountsEachPeriodAtItsOwnPrice(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Plus", 12, entity.ChangeTypeNewPurchase, 0)
	pay(t, db, u, "Plus", 1, entity.ChangeTypeRenewal, 0)

	q, err := quote(t, db, u, "Max", 12)
	if err != nil {
		t.Fatal(err)
	}
	// The yearly period is almost untouched and the renewed month has not
	// started: the credit is what was paid, never more.
	if q.Credit > 345000 || q.Credit < 344000 {
		t.Errorf("credit = %d, want just under 345000 (300000 + 45000)", q.Credit)
	}
}

func TestSwitchIsDerivedOnTheServer(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	if q, _ := quote(t, db, u, "Plus", 1); q.ChangeType != entity.ChangeTypeNewPurchase || q.Credit != 0 {
		t.Errorf("standard user quote = %+v, want a new purchase without credit", q)
	}
	pay(t, db, u, "Max", 1, entity.ChangeTypeNewPurchase, 0)
	if q, _ := quote(t, db, u, "Max", 12); q.ChangeType != entity.ChangeTypeRenewal || q.Credit != 0 {
		t.Errorf("same plan quote = %+v, want a renewal without credit", q)
	}
	if q, _ := quote(t, db, u, "Plus", 12); q.ChangeType != entity.ChangeTypeDowngrade || q.Credit == 0 {
		t.Errorf("lower plan quote = %+v, want a downgrade with credit", q)
	}
}

func TestSwitchIsRefusedWhenCreditCoversThePrice(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Max", 12, entity.ChangeTypeNewPurchase, 0)
	_, err := quote(t, db, u, "Basic", 1)
	if !errors.Is(err, checkoutSvc.ErrCreditCoversPrice) {
		t.Fatalf("err = %v, want ErrCreditCoversPrice", err)
	}
}

func TestPaidUpgradeClosesOldPeriodAndKeepsItsTokens(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Basic", 1, entity.ChangeTypeNewPurchase, 0)
	age(t, db, u, 15)
	q, err := quote(t, db, u, "Plus", 1)
	if err != nil {
		t.Fatal(err)
	}
	pay(t, db, u, "Plus", 1, entity.ChangeTypeUpgrade, q.Credit)

	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	if m.PlanName != entity.PlanNamePlus || m.ExpiredAt.Sub(time.Now().AddDate(0, 1, 0)).Abs() > time.Hour {
		t.Errorf("membership = %s until %v, want Plus for a month from now", m.PlanName, m.ExpiredAt)
	}
	var open int64
	db.Model(&entity.SubscriptionCycle{}).Where("membership_id = ? AND status = ?", m.ID, entity.CycleStatusActive).Count(&open)
	if open != 1 {
		t.Errorf("open periods = %d, want only the new one", open)
	}
	// Old periods give no credit a second time.
	if q2, _ := quote(t, db, u, "Max", 1); q2.Credit > 45000 {
		t.Errorf("credit after upgrade = %d, want at most the new month's 45000", q2.Credit)
	}
	if b := balance(t, db, u); b != 8 {
		t.Errorf("tokens = %d, want 8: Basic's 3 stay and Plus adds 5", b)
	}
	// Points follow what was actually paid for the membership.
	if want := int((45000 - q.Credit) / 1000); m.CurrentPoinBalance != 30+want {
		t.Errorf("poin = %d, want %d", m.CurrentPoinBalance, 30+want)
	}
}

func TestDowngradeKeepsTokens(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	pay(t, db, u, "Max", 1, entity.ChangeTypeNewPurchase, 0)
	age(t, db, u, 15)
	q, err := quote(t, db, u, "Basic", 12)
	if err != nil {
		t.Fatal(err)
	}
	pay(t, db, u, "Basic", 12, entity.ChangeTypeDowngrade, q.Credit)
	if b := balance(t, db, u); b != 46 {
		t.Errorf("tokens = %d, want 46: Max's 10 stay and Basic yearly adds 36", b)
	}
}

func ledgerOut(t *testing.T, db *gorm.DB, u entity.User, amount int64, source entity.TokenSourceType, at time.Time) {
	t.Helper()
	var w entity.TokenWallet
	must(t, db.Where("user_id = ?", u.ID).First(&w).Error)
	must(t, db.Create(&entity.TokenLedger{WalletID: w.ID, Direction: entity.DirectionOUT, Amount: amount, BalanceBefore: w.Balance,
		BalanceAfter: w.Balance - amount, SourceType: source, Description: "uji", OccurredAt: at, CreatedAt: at}).Error)
	must(t, db.Model(&w).Update("balance", w.Balance-amount).Error)
}

func topup(t *testing.T, db *gorm.DB, u entity.User, amount int64) {
	t.Helper()
	var w entity.TokenWallet
	if err := db.Where("user_id = ?", u.ID).First(&w).Error; err != nil {
		w = entity.TokenWallet{UserID: u.ID}
		must(t, db.Create(&w).Error)
	}
	must(t, db.Create(&entity.TokenLedger{WalletID: w.ID, Direction: entity.DirectionIN, Amount: amount, BalanceBefore: w.Balance,
		BalanceAfter: w.Balance + amount, SourceType: entity.SourceTypeTopup, Description: "voucher"}).Error)
	must(t, db.Model(&w).Update("balance", w.Balance+amount).Error)
}

func balance(t *testing.T, db *gorm.DB, u entity.User) int64 {
	t.Helper()
	var w entity.TokenWallet
	must(t, db.Where("user_id = ?", u.ID).First(&w).Error)
	return w.Balance
}

func TestMembershipTokensDoNotExpire(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	topup(t, db, u, 5)
	pay(t, db, u, "Basic", 1, entity.ChangeTypeNewPurchase, 0)
	ledgerOut(t, db, u, 1, entity.SourceTypeUsage, time.Now().UTC().AddDate(0, 0, -20))
	age(t, db, u, 31)
	must(t, expiry.Sync(context.Background(), db, u.ID, time.Now().UTC()))
	must(t, expiry.SweepDue(context.Background(), db, time.Now().UTC()))
	if b := balance(t, db, u); b != 7 {
		t.Errorf("balance a month later = %d, want 7: no token expires", b)
	}

	u2 := standardUser(t, db)
	pay(t, db, u2, "Plus", 12, entity.ChangeTypeNewPurchase, 0)
	age(t, db, u2, 400)
	must(t, expiry.Sync(context.Background(), db, u2.ID, time.Now().UTC()))
	if b := balance(t, db, u2); b != 60 {
		t.Errorf("balance after the year = %d, want 60", b)
	}
	res, err := newMembershipService(db).GetDashboard(context.Background(), u2.ID.String())
	if err != nil {
		t.Fatal(err)
	}
	if res.Wallet.TokenBalance != 60 {
		t.Errorf("dashboard tokens = %d, want 60", res.Wallet.TokenBalance)
	}
}

// The expiry mechanism stays available for a later rule: a grant that is
// given an end date still spends first and expires its unused part.
func TestGrantedTokensWithAnEndDateSpendFirstThenExpire(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	topup(t, db, u, 5)
	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	var w entity.TokenWallet
	must(t, db.Where("user_id = ?", u.ID).First(&w).Error)
	start := time.Now().UTC().AddDate(0, 0, -31)
	must(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&w).Update("balance", w.Balance+3).Error; err != nil {
			return err
		}
		return expiry.Grant(tx, u.ID, w.ID, m.ID, nil, 3, start, start.AddDate(0, 1, 0))
	}))
	ledgerOut(t, db, u, 1, entity.SourceTypeUsage, start.AddDate(0, 0, 10))
	must(t, expiry.Sync(context.Background(), db, u.ID, time.Now().UTC()))
	if b := balance(t, db, u); b != 5 {
		t.Errorf("balance = %d, want 5: 1 spent from the grant, its other 2 expired", b)
	}
}
