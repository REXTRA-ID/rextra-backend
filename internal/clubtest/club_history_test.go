package clubtest

import (
	"context"
	"testing"
	"time"

	dto_request "rextra-backend/internal/dto/request"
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
