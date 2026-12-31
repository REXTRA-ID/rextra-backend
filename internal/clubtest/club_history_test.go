package clubtest

import (
	"context"
	"slices"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// Riwayat Transaksi (UX Rextra Club 23): the list is split into Club and
// Token, a plan bought with tokens shows in both, and it can be searched by
// transaction ID or item name.

func historyTrx(t *testing.T, db *gorm.DB, u entity.User, kind entity.ChangeType, tokens int64, items string, status entity.PaymentStatus) entity.PaymentTransactions {
	t.Helper()
	id := "TRX-" + uuid.NewString()
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	trx := entity.PaymentTransactions{
		TransactionID: id, UserID: u.ID, ChangeType: kind, ToPlan: "Plus", ToDurationMonths: 1, TokenTopupAmount: tokens,
		TotalAmount: 48500, MerchantRef: id, PaymentStatus: status, Items: datatypes.JSON(items), ExpiresAt: &expires,
	}
	must(t, db.Create(&trx).Error)
	return trx
}

func history(t *testing.T, db *gorm.DB, u entity.User, req dto_request.MyTransactionFilterRequest) []string {
	t.Helper()
	res, total, err := topupService(db, &fakeXendit{}).GetTransactions(context.Background(), u.ID, req)
	must(t, err)
	if int(total) != len(res) {
		t.Fatalf("total = %d, rows = %d", total, len(res))
	}
	ids := []string{}
	for _, r := range res {
		ids = append(ids, r.TransactionID)
	}
	return ids
}

const (
	planItems     = `[{"type":"membership","name":"REXTRA Club Plus","description":"Durasi 1 bulan"}]`
	tokenItems    = `[{"type":"token_topup","name":"Top up REXTRA Token","description":"25 token"}]`
	combinedItems = `[{"type":"membership","name":"Upgrade Membership — Basic → Max","description":"Durasi 12 bulan"},{"type":"token_addon","name":"Top up REXTRA Token","description":"10 token"}]`
)

func TestHistoryCategoriesPutAPlanWithTokensInBoth(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	plan := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusPaid)
	token := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusPaid)
	both := historyTrx(t, db, u, entity.ChangeTypeUpgrade, 10, combinedItems, entity.PaymentStatusPending)

	has := func(ids []string, want ...string) bool {
		if len(ids) != len(want) {
			return false
		}
		set := map[string]bool{}
		for _, id := range ids {
			set[id] = true
		}
		for _, id := range want {
			if !set[id] {
				return false
			}
		}
		return true
	}
	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{Category: "club"}); !has(got, plan.TransactionID, both.TransactionID) {
		t.Errorf("club = %v", got)
	}
	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{Category: "token"}); !has(got, token.TransactionID, both.TransactionID) {
		t.Errorf("token = %v", got)
	}
	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{}); !has(got, plan.TransactionID, token.TransactionID, both.TransactionID) {
		t.Errorf("all = %v", got)
	}
}

func TestHistorySearchFindsIDOrItemName(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	plan := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusPaid)
	token := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusPaid)

	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{Search: plan.TransactionID[4:16]}); len(got) != 1 || got[0] != plan.TransactionID {
		t.Errorf("search by id = %v", got)
	}
	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{Search: "  top UP "}); len(got) != 1 || got[0] != token.TransactionID {
		t.Errorf("search by item = %v", got)
	}
	// The JSON keys are not item text.
	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{Search: "description"}); len(got) != 0 {
		t.Errorf("search matched a key: %v", got)
	}
	// LIKE wildcards are plain text.
	if got := history(t, db, u, dto_request.MyTransactionFilterRequest{Search: "%"}); len(got) != 0 {
		t.Errorf("search %% = %v", got)
	}
}

// A pending invoice past its deadline can no longer be paid, so the app
// needs the deadline to show it as failed.
func TestHistoryRowsCarryTheDeadlineAndTokens(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	trx := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusPending)
	res, _, err := topupService(db, &fakeXendit{}).GetTransactions(context.Background(), u.ID, dto_request.MyTransactionFilterRequest{})
	must(t, err)
	if len(res) != 1 || res[0].ExpiresAt != trx.ExpiresAt.Format(time.RFC3339) || res[0].TokenAmount != 25 {
		t.Fatalf("row = %+v", res)
	}
}

// Filter status (user's request, 2026-12-28) follows what the app shows: a
// pending invoice past its deadline is Gagal, not Menunggu Pembayaran.
func TestHistoryStateFilterMatchesWhatTheAppShows(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	paid := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusPaid)
	waiting := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusPending)
	late := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusPending)
	must(t, db.Model(&late).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	expired := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusExpired)
	failed := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusFailed)
	cancelled := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusCanceled)

	for state, want := range map[string][]string{
		"success":   {paid.TransactionID},
		"pending":   {waiting.TransactionID},
		"failed":    {late.TransactionID, expired.TransactionID, failed.TransactionID},
		"cancelled": {cancelled.TransactionID},
	} {
		got := history(t, db, u, dto_request.MyTransactionFilterRequest{State: state})
		set := map[string]bool{}
		for _, id := range got {
			set[id] = true
		}
		ok := len(got) == len(want)
		for _, id := range want {
			ok = ok && set[id]
		}
		if !ok {
			t.Errorf("state %s = %v, want %v", state, got, want)
		}
	}
}

func repeatOf(t *testing.T, db *gorm.DB, u entity.User, id string) dto_response.CheckoutRepeatResponse {
	t.Helper()
	res, err := topupService(db, &fakeXendit{}).Repeat(context.Background(), u.ID, id)
	must(t, err)
	return res
}

// Ulangi Transaksi for a token top-up brings back the same bundle, or the
// same amount when it was a custom one or the bundle is gone.
func TestRepeatTokenTopupKeepsTheAmount(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	bundles := seedBundles(t, db)
	b25 := bundles[25]

	custom := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 37, tokenItems, entity.PaymentStatusCanceled)
	if r := repeatOf(t, db, u, custom.TransactionID); r.TokenAmount != 37 || r.TokenBundlePackageID != nil || !r.BundleAvailable || r.ChangeType != "TOKEN_TOPUP" {
		t.Errorf("custom repeat = %+v", r)
	}

	byBundle := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusExpired)
	must(t, db.Model(&byBundle).Update("token_bundle_package_id", b25.ID).Error)
	if r := repeatOf(t, db, u, byBundle.TransactionID); r.TokenAmount != 25 || r.TokenBundlePackageID == nil || *r.TokenBundlePackageID != b25.ID.String() {
		t.Errorf("bundle repeat = %+v", r)
	}

	must(t, db.Model(&b25).Update("is_active", false).Error)
	if r := repeatOf(t, db, u, byBundle.TransactionID); r.TokenAmount != 25 || r.TokenBundlePackageID != nil || r.BundleAvailable {
		t.Errorf("inactive bundle repeat = %+v", r)
	}
}

// For a plan, the same plan and length if they are still sold; the app
// sends the user to the plan list otherwise.
func TestRepeatPlanChecksItIsStillSold(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	p := plan(t, db, "Plus")
	month := activeDurations(p)[1]
	trx := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusCanceled)
	must(t, db.Model(&trx).Updates(map[string]any{"plan_id": p.ID, "duration_id": month.ID}).Error)

	if r := repeatOf(t, db, u, trx.TransactionID); !r.PlanAvailable || r.PlanID == nil || *r.DurationID != month.ID.String() {
		t.Errorf("repeat = %+v", r)
	}
	must(t, db.Model(&entity.PlanDuration{}).Where("id = ?", month.ID).Update("is_active", false).Error)
	if r := repeatOf(t, db, u, trx.TransactionID); r.PlanAvailable {
		t.Errorf("inactive duration still available: %+v", r)
	}
	must(t, db.Model(&entity.PlanDuration{}).Where("id = ?", month.ID).Update("is_active", true).Error)
	must(t, db.Model(&entity.MembershipPlans{}).Where("id = ?", p.ID).Update("status", entity.PlanStatusInactive).Error)
	if r := repeatOf(t, db, u, trx.TransactionID); r.PlanAvailable {
		t.Errorf("inactive plan still available: %+v", r)
	}
}

// A new invoice cannot be made while another one waits to be paid: the
// repeat says which one, so the app can open it instead.
func TestRepeatPointsToTheWaitingInvoice(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	old := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 25, tokenItems, entity.PaymentStatusCanceled)
	if r := repeatOf(t, db, u, old.TransactionID); r.PendingTransactionID != "" {
		t.Fatalf("pending = %q with nothing waiting", r.PendingTransactionID)
	}
	waiting := historyTrx(t, db, u, entity.ChangeTypeTokenTopup, 10, tokenItems, entity.PaymentStatusPending)
	if r := repeatOf(t, db, u, old.TransactionID); r.PendingTransactionID != waiting.TransactionID {
		t.Errorf("pending = %q, want %q", r.PendingTransactionID, waiting.TransactionID)
	}
}

// The period filter goes by the date the app shows: the payment, else the
// order (user's decision, 2026-12-31).
func TestHistoryPeriod(t *testing.T) {
	db := setup(t)
	u := newUser(t, db)
	day := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.FixedZone("WIB", 7*3600)) }
	put := func(made time.Time, paid *time.Time) string {
		trx := historyTrx(t, db, u, entity.ChangeTypeNewPurchase, 0, planItems, entity.PaymentStatusPaid)
		must(t, db.Model(&entity.PaymentTransactions{}).Where("transaction_id = ?", trx.TransactionID).
			UpdateColumns(map[string]any{"created_at": made, "paid_at": paid}).Error)
		return trx.TransactionID
	}
	late, start, next := day(11, 1), day(10, 0), day(12, 0)
	paidNextDay := put(day(10, 23), &late)
	firstMoment := put(start, nil)
	put(next, nil)

	list := func(from, to time.Time) []string { return history(t, db, u, dto_request.MyTransactionFilterRequest{From: from, To: to}) }
	if got := list(day(11, 0), next); !slices.Equal(got, []string{paidNextDay}) {
		t.Errorf("11 Dec = %v", got)
	}
	if got := list(start, day(11, 0)); !slices.Equal(got, []string{firstMoment}) {
		t.Errorf("10 Dec = %v", got)
	}
	if got := list(day(1, 0), day(32, 0)); len(got) != 3 {
		t.Errorf("31 days = %v", got)
	}
	if got := list(time.Time{}, time.Time{}); len(got) != 3 {
		t.Errorf("older app without dates = %v", got)
	}
	for _, bad := range [][2]time.Time{{day(1, 0), day(33, 0)}, {next, start}, {start, {}}, {{}, next}} {
		if _, _, err := topupService(db, &fakeXendit{}).GetTransactions(context.Background(), u.ID, dto_request.MyTransactionFilterRequest{From: bad[0], To: bad[1]}); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}
