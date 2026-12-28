package clubtest

import (
	"context"
	"errors"
	"testing"

	seeds "rextra-backend/db/seeder/seeds"
	dto_request "rextra-backend/internal/dto/request"
	"rextra-backend/internal/entity"
	checkout "rextra-backend/internal/modules/checkout"
	checkoutSvc "rextra-backend/internal/modules/checkout/service"
	tokenRepo "rextra-backend/internal/modules/token/repository"
	tokenSvc "rextra-backend/internal/modules/token/service"
	historyRepo "rextra-backend/internal/modules/transaction_history/repository"
	historySvc "rextra-backend/internal/modules/transaction_history/service"
	"rextra-backend/internal/pkg/xendit"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Token REXTRA top-up (RFS Rextra Club G.2): bundles priced from the tier,
// a custom amount of 1–5.000 tokens, Rp3.500 admin fee, paid through Xendit
// like a plan, and the tokens land in the wallet without an end date.

func TestTokenPriceFollowsTheRFSTiers(t *testing.T) {
	for n, want := range map[int64]int64{
		1: 1000, 9: 9000, 10: 9500, 24: 22800, 25: 22500, 100: 90000, 101: 85850,
		250: 212500, 251: 200800, 1000: 800000, 1001: 750750, 5000: 3750000,
	} {
		if got := checkoutSvc.TokenPrice(n); got != want {
			t.Errorf("TokenPrice(%d) = %d, want %d", n, got, want)
		}
	}
}

func topupService(db *gorm.DB, x *fakeXendit) checkoutSvc.CheckoutService {
	return checkout.NewService(db, x, newPaymentServiceWith(db, x))
}

func buyTokens(t *testing.T, db *gorm.DB, x *fakeXendit, u entity.User, req dto_request.TokenTopupRequest) (string, error) {
	t.Helper()
	if req.PaymentMethod == "" {
		req.PaymentMethod = "QRIS"
	}
	res, err := topupService(db, x).InitiateTopup(context.Background(), u.ID, req)
	return res.TransactionID, err
}

func seedBundles(t *testing.T, db *gorm.DB) map[int64]entity.TokenBundlePackage {
	t.Helper()
	must(t, seeds.SeedTokenBundles(db))
	opts, err := topupService(db, &fakeXendit{}).TopupOptions(context.Background())
	must(t, err)
	out := map[int64]entity.TokenBundlePackage{}
	for _, b := range opts.Bundles {
		out[b.TokenAmount] = entity.TokenBundlePackage{ID: uuid.MustParse(b.ID), Name: b.Name, TokenAmount: b.TokenAmount, PriceRp: b.PriceRp}
	}
	return out
}

// The seeded bundles are the RFS tier price, at most six of them.
func TestTopupOptionsOfferSixBundlesAtTheTierPrice(t *testing.T) {
	db := setup(t)
	must(t, seeds.SeedTokenBundles(db))
	opts, err := topupService(db, &fakeXendit{}).TopupOptions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]int64{10: 9500, 25: 22500, 50: 45000, 100: 90000, 250: 200000, 500: 400000}
	if len(opts.Bundles) != 6 {
		t.Fatalf("bundles = %+v, want 6", opts.Bundles)
	}
	for i, b := range opts.Bundles {
		if want[b.TokenAmount] != b.PriceRp {
			t.Errorf("%s: %d tokens Rp%d, want Rp%d", b.Name, b.TokenAmount, b.PriceRp, want[b.TokenAmount])
		}
		if i > 0 && b.TokenAmount < opts.Bundles[i-1].TokenAmount {
			t.Errorf("bundles not in order: %+v", opts.Bundles)
		}
	}
	labels := map[int64]string{50: "Popular", 250: "Best Value"}
	for _, b := range opts.Bundles {
		got := ""
		if b.Label != nil {
			got = *b.Label
		}
		if got != labels[b.TokenAmount] {
			t.Errorf("%d tokens: label %q, want %q", b.TokenAmount, got, labels[b.TokenAmount])
		}
	}
	if opts.MinTokens != 1 || opts.MaxTokens != 5000 || opts.AdminFee != 3500 {
		t.Errorf("limits = %d..%d fee %d", opts.MinTokens, opts.MaxTokens, opts.AdminFee)
	}
	if len(opts.Tiers) != 6 || opts.Tiers[0].PricePerToken != 1000 || opts.Tiers[5].PricePerToken != 750 || opts.Tiers[5].ToTokens != 0 {
		t.Errorf("tiers = %+v", opts.Tiers)
	}
}

func TestCustomTopupCreditsTheWalletOncePaid(t *testing.T) {
	db := setup(t)
	u := newUser(t, db) // a Standard account without a membership row can buy
	x := &fakeXendit{status: xendit.StatusRequiresAction}
	id, err := buyTokens(t, db, x, u, dto_request.TokenTopupRequest{TokenAmount: 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(x.created) != 1 || x.created[0].Amount != 27000+3500 {
		t.Fatalf("xendit request = %+v, want Rp30.500", x.created)
	}
	trx := trxByID(t, db, id)
	if trx.ChangeType != entity.ChangeTypeTokenTopup || trx.TokenTopupAmount != 30 || trx.TokenTopupPrice != 27000 ||
		trx.AdminFee != 3500 || trx.TotalAmount != 30500 || trx.PlanID != nil {
		t.Fatalf("transaction = %+v", trx)
	}

	svc := topupService(db, x)
	x.status = xendit.StatusSucceeded
	for i := 0; i < 2; i++ { // polling twice must not credit twice
		res, err := svc.GetTransaction(context.Background(), u.ID, id)
		if err != nil || res.PaymentStatus != "paid" {
			t.Fatalf("status = %s (%v), want paid", res.PaymentStatus, err)
		}
		// The status page shows what was bought.
		if res.ChangeType != "TOKEN_TOPUP" || res.TokenAmount != 30 {
			t.Errorf("detail = %s, %d tokens", res.ChangeType, res.TokenAmount)
		}
	}
	if b := balance(t, db, u); b != 30 {
		t.Errorf("wallet = %d, want 30", b)
	}
	var ledger []entity.TokenLedger
	must(t, db.Joins("JOIN token_wallet w ON w.id = token_ledger.wallet_id").Where("w.user_id = ?", u.ID).Find(&ledger).Error)
	if len(ledger) != 1 || ledger[0].SourceType != entity.SourceTypeTopup || ledger[0].Amount != 30 {
		t.Errorf("ledger = %+v", ledger)
	}
	var top entity.TopupTransaction
	must(t, db.Where("invoice_id = ?", id).First(&top).Error)
	if top.Status != entity.TopupStatusSuccess || top.Type != entity.TopupTypeCustom || top.TokenAmount != 30 || top.TotalPriceRp != 27000 || top.LedgerID == nil {
		t.Errorf("topup record = %+v", top)
	}
	// The wallet history the app shows says what the tokens were for.
	walletSvc := tokenSvc.NewWalletService(tokenRepo.NewTokenWalletRepository(db), tokenRepo.NewTokenLedgerRepository(db), db)
	entries, _, err := walletSvc.GetMyHistory(context.Background(), u.ID.String(), 1, 10)
	if err != nil || len(entries) != 1 || entries[0].Description != "Beli 30 token" || entries[0].Amount != 30 || entries[0].Direction != "IN" {
		t.Errorf("wallet history = %+v (%v)", entries, err)
	}
	// The history lists the purchase once, under tokens, not under the Club.
	hist := historySvc.NewHistoryService(historyRepo.NewHistoryRepository(db))
	for tab, want := range map[string]int64{"": 1, "token": 1, "club": 0} {
		res, err := hist.GetTransactions(context.Background(), u.ID, dto_request.HistoryTransactionFilter{Tab: tab})
		if err != nil || res.Total != want {
			t.Errorf("history tab %q = %d items (%v), want %d", tab, res.Total, err, want)
		}
	}
	// It shows what was paid and how, as the Club rows do.
	res, err := hist.GetTransactions(context.Background(), u.ID, dto_request.HistoryTransactionFilter{Tab: "token"})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("token tab = %+v (%v)", res, err)
	}
	if it := res.Items[0]; it.Amount != 30500 || it.PaymentMethod == nil || *it.PaymentMethod != "QRIS" || it.Description != "Beli 30 token" {
		t.Errorf("token tab item: Rp%d via %v, %q; want Rp30500 via QRIS, \"Beli 30 token\"", it.Amount, it.PaymentMethod, it.Description)
	}
	// Buying tokens is not a plan purchase: no plan, no points.
	var m entity.Memberships
	if err := db.Where("user_id = ?", u.ID).First(&m).Error; err == nil && (m.PlanName != entity.PlanNameStandard && m.PlanName != entity.PlanNameStarter || m.CurrentPoinBalance != 0) {
		t.Errorf("membership changed: %+v", m)
	}
}

func TestBundleTopupChargesTheBundlePrice(t *testing.T) {
	db := setup(t)
	bundles := seedBundles(t, db)
	u := standardUser(t, db)
	x := &fakeXendit{status: xendit.StatusSucceeded}
	b := bundles[50].ID.String()
	id, err := buyTokens(t, db, x, u, dto_request.TokenTopupRequest{BundleID: &b})
	if err != nil {
		t.Fatal(err)
	}
	if trx := trxByID(t, db, id); trx.TotalAmount != 48500 || trx.TokenTopupAmount != 50 || trx.TokenBundlePackageID == nil {
		t.Fatalf("transaction = %+v", trx)
	}
	before := walletOrZero(db, u)
	if _, err := topupService(db, x).GetTransaction(context.Background(), u.ID, id); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, db, u) - before; got != 50 {
		t.Errorf("wallet grew by %d, want 50", got)
	}
	var top entity.TopupTransaction
	must(t, db.Where("invoice_id = ?", id).First(&top).Error)
	if top.Type != entity.TopupTypeBundle || top.BundlePackageID == nil {
		t.Errorf("topup record = %+v", top)
	}
}

func TestWalletHistoryShowsTheNewestFirst(t *testing.T) {
	db := setup(t)
	seedBundles(t, db)
	u := standardUser(t, db)
	x := &fakeXendit{status: xendit.StatusSucceeded}
	for _, n := range []int64{30, 50} {
		id, err := buyTokens(t, db, x, u, dto_request.TokenTopupRequest{TokenAmount: n})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := topupService(db, x).GetTransaction(context.Background(), u.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	walletSvc := tokenSvc.NewWalletService(tokenRepo.NewTokenWalletRepository(db), tokenRepo.NewTokenLedgerRepository(db), db)
	entries, _, err := walletSvc.GetMyHistory(context.Background(), u.ID.String(), 1, 10)
	if err != nil || len(entries) != 2 || entries[0].Amount != 50 || entries[1].Amount != 30 {
		t.Errorf("wallet history = %+v (%v), want 50 then 30", entries, err)
	}
}

func TestTopupRefusesWhatIsNotOnOffer(t *testing.T) {
	db := setup(t)
	bundles := seedBundles(t, db)
	x := &fakeXendit{}
	b := bundles[10].ID.String()
	unknown := "00000000-0000-0000-0000-000000000001"
	for name, req := range map[string]dto_request.TokenTopupRequest{
		"zero":              {TokenAmount: 0},
		"over 5.000":        {TokenAmount: 5001},
		"bundle and amount": {BundleID: &b, TokenAmount: 10},
		"unknown bundle":    {BundleID: &unknown},
		"unknown method":    {TokenAmount: 10, PaymentMethod: "LINKAJA"},
		"OVO, no number":    {TokenAmount: 10, PaymentMethod: "OVO"},
	} {
		if _, err := buyTokens(t, db, x, standardUser(t, db), req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if len(x.created) != 0 {
		t.Errorf("Xendit was asked for %d refused purchases", len(x.created))
	}
}

// One unpaid payment at a time, plan or tokens, like checkout.
func TestTopupPointsToTheUnpaidPayment(t *testing.T) {
	db := setup(t)
	u := standardUser(t, db)
	x := &fakeXendit{status: xendit.StatusRequiresAction}
	first, err := initiate(t, db, x, u, "Basic", 1, "QRIS")
	if err != nil {
		t.Fatal(err)
	}
	_, err = buyTokens(t, db, x, u, dto_request.TokenTopupRequest{TokenAmount: 10})
	var pending *checkoutSvc.ErrPendingTransactionExists
	if !errors.As(err, &pending) || pending.TransactionID != first {
		t.Errorf("err = %v, want the pending %s", err, first)
	}
}

func walletOrZero(db *gorm.DB, u entity.User) int64 {
	var w entity.TokenWallet
	if err := db.Where("user_id = ?", u.ID).First(&w).Error; err != nil {
		return 0
	}
	return w.Balance
}

// A bundle added at plan checkout is paid with the plan, so its tokens land
// with the plan's own, once, and the purchase is listed once.
func TestBundleBoughtWithAPlanIsCredited(t *testing.T) {
	db := setup(t)
	bundles := seedBundles(t, db)
	u := standardUser(t, db)
	x := &fakeXendit{}
	p := plan(t, db, "Basic")
	d := activeDurations(p)[1]
	b := bundles[50].ID.String()
	svc := topupService(db, x)
	res, err := svc.Initiate(context.Background(), u.ID, dto_request.CheckoutInitiateRequest{
		PlanID: p.ID.String(), DurationID: d.ID.String(), PaymentMethod: "QRIS", TokenBundlePackageID: &b,
	})
	if err != nil {
		t.Fatal(err)
	}
	if trx := trxByID(t, db, res.TransactionID); trx.TotalAmount != 30000+45000+3500 || trx.TokenTopupAmount != 50 {
		t.Fatalf("transaction = %+v", trx)
	}
	before := walletOrZero(db, u)
	x.status = xendit.StatusSucceeded
	for i := 0; i < 2; i++ { // polling twice must not credit twice
		if r, err := svc.GetTransaction(context.Background(), u.ID, res.TransactionID); err != nil || r.PaymentStatus != "paid" {
			t.Fatalf("status = %s (%v), want paid", r.PaymentStatus, err)
		}
	}
	want := int64(d.TokenAmount) + 50
	if got := balance(t, db, u) - before; got != want {
		t.Errorf("wallet grew by %d, want %d (plan %d + bundle 50)", got, want, d.TokenAmount)
	}
	var m entity.Memberships
	must(t, db.Where("user_id = ?", u.ID).First(&m).Error)
	if m.PlanName != "Basic" || int64(m.CurrentTokenBalance) != balance(t, db, u) {
		t.Errorf("membership = %s with %d tokens, wallet %d", m.PlanName, m.CurrentTokenBalance, balance(t, db, u))
	}
	walletSvc := tokenSvc.NewWalletService(tokenRepo.NewTokenWalletRepository(db), tokenRepo.NewTokenLedgerRepository(db), db)
	entries, _, err := walletSvc.GetMyHistory(context.Background(), u.ID.String(), 1, 10)
	bought := 0
	for _, e := range entries {
		if e.Description == "Beli 50 token" && e.Amount == 50 && e.Direction == "IN" {
			bought++
		}
	}
	if err != nil || bought != 1 {
		t.Errorf("wallet history = %+v (%v), want one \"Beli 50 token\" entry", entries, err)
	}
	hist := historySvc.NewHistoryService(historyRepo.NewHistoryRepository(db))
	all, err := hist.GetTransactions(context.Background(), u.ID, dto_request.HistoryTransactionFilter{})
	if err != nil || len(all.Items) != 1 || all.Items[0].Amount != 78500 || all.Items[0].Description != "Membership Basic - 1 Bulan + 50 token" {
		t.Errorf("history = %+v (%v), want one Club row of Rp78.500 naming the tokens", all.Items, err)
	}
}
