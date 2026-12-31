package service

import (
	"encoding/json"
	"gorm.io/gorm/clause"
	"rextra-backend/internal/modules/token/expiry"
	"os"
	"context"
	"errors"
	"strings"
	"fmt"
	"log"
	"math"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	payrepo "rextra-backend/internal/modules/payment/repository"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/xendit"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type (
	PaymentTransactionService interface {
		GetMyTransactions(ctx context.Context, userID string, req dto_request.MyTransactionFilterRequest) (dto_response.PaginatedPaymentTransactionResponse, error)
		GetTransactionDetail(ctx context.Context, transactionID, ownerUserID string) (dto_response.GetPaymentTransactionDetailResponse, error)
		GetAllTransactions(ctx context.Context, req dto_request.PaymentTransactionFilterRequest) (dto_response.PaginatedPaymentTransactionResponse, error)
		CancelTransaction(ctx context.Context, transactionID string, req dto_request.CancelTransactionRequest) error
		HandleXenditWebhook(ctx context.Context, callbackToken string, rawBody []byte) error
		SyncWithGateway(ctx context.Context, transactionID string) error
		CalculatePrice(ctx context.Context, req dto_request.CalculatePriceRequest, userID string) (dto_response.PriceCalculationResponse, error)
		SimulatePayment(ctx context.Context, transactionID string) error
	}

	paymentTransactionService struct {
		paymentRepo        payrepo.PaymentTransactionsRepository
		membershipRepo     payrepo.MembershipWriter
		planRepo           payrepo.MembershipPlanReader
		durationRepo       payrepo.PlanDurationReader
		cycleRepo          payrepo.SubscriptionCycleWriter
		discountRepo       payrepo.DiscountReader
		redemptionRepo     payrepo.DiscountRedemptionWriter
		redemptionReverser payrepo.DiscountRedemptionReverser
		tokenLedgerRepo    payrepo.TokenLedgerWriter
		topupTrxRepo       payrepo.TopupTransactionWriter
		tokenWalletRepo    payrepo.TokenWalletUpdater
		poinRepo           payrepo.PoinTransactionWriter
		accessMappingRepo  payrepo.DurationAccessMappingReader
		quotaRepo          payrepo.UserEntitlementQuotaWriter
		gateway            xendit.Client
		db                 *gorm.DB
	}

	priceCalculationResult struct {
		SubtotalAmount int64
		DiscountAmount int64
		DurationCredit int64
		TotalAmount    int64
		DiscountID     *uuid.UUID
	}
)

func NewPaymentTransactionService(
	paymentRepo payrepo.PaymentTransactionsRepository,
	membershipRepo payrepo.MembershipWriter,
	planRepo payrepo.MembershipPlanReader,
	durationRepo payrepo.PlanDurationReader,
	cycleRepo payrepo.SubscriptionCycleWriter,
	discountRepo payrepo.DiscountReader,
	redemptionRepo payrepo.DiscountRedemptionWriter,
	redemptionReverser payrepo.DiscountRedemptionReverser,
	tokenLedgerRepo payrepo.TokenLedgerWriter,
	topupTrxRepo payrepo.TopupTransactionWriter,
	tokenWalletRepo payrepo.TokenWalletUpdater,
	poinRepo payrepo.PoinTransactionWriter,
	accessMappingRepo payrepo.DurationAccessMappingReader,
	quotaRepo payrepo.UserEntitlementQuotaWriter,
	gateway xendit.Client,
	db *gorm.DB,
) PaymentTransactionService {
	return &paymentTransactionService{
		paymentRepo:        paymentRepo,
		membershipRepo:     membershipRepo,
		planRepo:           planRepo,
		durationRepo:       durationRepo,
		cycleRepo:          cycleRepo,
		discountRepo:       discountRepo,
		redemptionRepo:     redemptionRepo,
		redemptionReverser: redemptionReverser,
		tokenLedgerRepo:    tokenLedgerRepo,
		topupTrxRepo:       topupTrxRepo,
		tokenWalletRepo:    tokenWalletRepo,
		poinRepo:           poinRepo,
		accessMappingRepo:  accessMappingRepo,
		quotaRepo:          quotaRepo,
		gateway:            gateway,
		db:                 db,
	}
}

// pointRate is the purchase reward: 1 poin per Rp1.000 paid (RFS F.2).
const pointRate = 1000

// settlePaid activates a paid transaction exactly once. The webhook, polling
// and the simulator can all report the same payment at the same time, so the
// row is locked and its status read again inside the lock. Money received
// for a cancelled or expired invoice still activates the plan.
func (s *paymentTransactionService) settlePaid(ctx context.Context, transactionID string, paidAt time.Time, rawBody []byte) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var trx entity.PaymentTransactions
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("transaction_id = ?", transactionID).First(&trx).Error; err != nil { return err }
		switch trx.PaymentStatus {
		case entity.PaymentStatusPending, entity.PaymentStatusCanceled, entity.PaymentStatusExpired:
		default:
			return nil
		}
		// Deleting an account first asks Xendit about its open bills, so this
		// is rare: the bill was cancelled or ran out, the account was
		// deleted, and then the money came. Nothing can be activated, and
		// the user bears it (user's decision, 2026-12-31).
		gone, err := ownerGone(tx, trx)
		if err != nil { return err }
		if gone {
			log.Printf("[PAYMENT] %s was paid after its account was deleted", trx.TransactionID)
			trx.MarkPaid(paidAt, nil)
			note := "Akun sudah dihapus sebelum pembayaran masuk."
			trx.CancelNote = &note
			_, err := s.paymentRepo.Update(ctx, tx, trx)
			return err
		}
		return s.activatePaid(ctx, tx, trx, paidAt, rawBody)
	})
}

// ownerGone tells whether the account behind a transaction was deleted. What
// the gateway sends about it then names the payer and must not be stored.
func ownerGone(tx *gorm.DB, trx entity.PaymentTransactions) (bool, error) {
	var n int64
	err := tx.Model(&entity.User{}).Where("id = ?", trx.UserID).Count(&n).Error
	return n == 0, err
}

// membershipTokensExpire: membership tokens have no end date for now (user's
// decision, 2026-12-28). Set to true to make them last only their period.
const membershipTokensExpire = false

func (s *paymentTransactionService) activatePaid(ctx context.Context, tx *gorm.DB, trx entity.PaymentTransactions, paidAt time.Time, rawBody []byte) error {
		trx.MarkPaid(paidAt, rawBody)
		if _, err := s.paymentRepo.Update(ctx, tx, trx); err != nil { return err }
		if err := recordPromoUse(tx, trx); err != nil { return err }
		if trx.ChangeType == entity.ChangeTypeTokenTopup { return creditTopup(tx, trx, paidAt) }

		plan, err := s.planRepo.GetByID(ctx, tx, *trx.PlanID)
		if err != nil { return fmt.Errorf("plan not found: %v", err) }

		duration, err := s.durationRepo.GetByID(ctx, tx, *trx.DurationID)
		if err != nil { return fmt.Errorf("duration not found: %v", err) }

		membership, err := s.membershipRepo.GetByUserID(ctx, tx, trx.UserID)
		isNew := errors.Is(err, gorm.ErrRecordNotFound)
		if isNew {
			membership = entity.NewMembership(trx.UserID, entity.PlanName(plan.PlanName))
			membership.ID = uuid.New()
		}

		now := time.Now().UTC()
		// Switching to another plan while a paid one runs: the unused value
		// was credited at checkout, so the old periods close now. Their
		// tokens stay in the wallet (membership tokens do not expire).
		switching := !isNew && membership.IsActive && membership.PlanName != plan.PlanName &&
			membership.PlanName != entity.PlanNameStandard && membership.PlanName != entity.PlanNameStarter &&
			membership.ExpiredAt != nil && membership.ExpiredAt.After(now)
		if err := expiry.SyncTx(tx, trx.UserID, now); err != nil { return fmt.Errorf("failed sync tokens: %v", err) }
		if switching {
			if err := tx.Model(&entity.SubscriptionCycle{}).Where("membership_id = ? AND status = ?", membership.ID, entity.CycleStatusActive).
				Updates(map[string]any{"status": entity.CycleStatusCompleted, "end_date": now}).Error; err != nil { return fmt.Errorf("failed close periods: %v", err) }
		}

		membership.Activate(&plan, &duration)
		periodEnd := *membership.ExpiredAt
		periodStart := periodEnd.AddDate(0, -duration.DurationMonths, 0)
		// Save a first membership now: the poin transaction, token grant and
		// entitlement quotas below reference it by foreign key.
		if isNew {
			if _, err := s.membershipRepo.Create(ctx, tx, membership); err != nil { return fmt.Errorf("failed create membership: %v", err) }
		}

		value := trx.SubtotalAmount - trx.TokenTopupPrice - (trx.DiscountAmount - trx.TokenDiscountAmount)
		if value < 0 { value = 0 }
		lastCycle, _ := s.cycleRepo.GetLastCycleNumber(ctx, tx, membership.ID)
		cycle := entity.NewSubscriptionCycle(membership.ID, trx.DurationID, string(plan.PlanName), plan.TierLabel, duration.DurationMonths, periodStart, trx.TotalAmount, *trx.PaymentMethod, trx.TransactionID, lastCycle+1)
		cycle.ID = uuid.New()
		cycle.EndDate = &periodEnd
		cycle.Value = value
		cycle.TokensGranted = int64(duration.TokenAmount)
		if _, err := s.cycleRepo.Create(ctx, tx, cycle); err != nil { return fmt.Errorf("failed create cycle: %v", err) }

		if duration.TokenAmount > 0 {
			wallet, err := s.tokenWalletRepo.GetOrCreateByUserID(ctx, tx, trx.UserID)
			if err != nil { return fmt.Errorf("failed get/create wallet: %v", err) }

			ledger := entity.TokenLedger{WalletID: wallet.ID, Direction: entity.DirectionIN, Amount: int64(duration.TokenAmount), BalanceBefore: wallet.Balance, BalanceAfter: wallet.Balance + int64(duration.TokenAmount), SourceType: entity.SourceTypeMembership, Description: "Membership tokens"}
			if _, err := s.tokenLedgerRepo.Create(ctx, tx, ledger); err != nil { return fmt.Errorf("failed create ledger: %v", err) }

			if _, err := s.tokenWalletRepo.AddBalance(ctx, tx, trx.UserID, int64(duration.TokenAmount)); err != nil { return fmt.Errorf("failed add balance: %v", err) }
			if membershipTokensExpire {
				if err := expiry.Grant(tx, trx.UserID, wallet.ID, membership.ID, &cycle.ID, int64(duration.TokenAmount), now, periodEnd); err != nil { return fmt.Errorf("failed grant tokens: %v", err) }
			}
			membership.CurrentTokenBalance += duration.TokenAmount
		}

		// A token bundle bought with the plan: its tokens land now too. The
		// purchase stays one Club transaction, so no separate top-up record.
		if trx.TokenTopupAmount > 0 {
			if _, err := creditBoughtTokens(tx, trx); err != nil { return err }
			membership.CurrentTokenBalance += int(trx.TokenTopupAmount)
		}

		// Points follow what was actually paid for the membership: 1 poin
		// per Rp1.000, after promo and switch credit, without admin fee.
		paid := value - trx.DurationCredit
		if points := int(paid / pointRate); duration.PointsActive && points > 0 {
			poinBefore := membership.CurrentPoinBalance
			membership.CurrentPoinBalance += points
			poinTrx := entity.NewPoinTransaction(trx.UserID, membership.ID, entity.PoinTypeEarn, entity.PoinSourceMembershipPurchase, poinBefore, points, &trx.ID, "Poin membership")
			if _, err := s.poinRepo.Create(ctx, tx, poinTrx); err != nil { return fmt.Errorf("failed create poin trx: %v", err) }
		}

		s.provisionEntitlementQuotas(ctx, tx, membership, duration)

		if _, err := s.membershipRepo.Update(ctx, tx, membership); err != nil { return fmt.Errorf("failed update membership: %v", err) }

		return nil
}

func (s *paymentTransactionService) provisionEntitlementQuotas(ctx context.Context, tx *gorm.DB, membership entity.Memberships, duration entity.PlanDuration) error {
	if err := s.quotaRepo.InvalidateByMembershipID(ctx, tx, membership.ID); err != nil { return err }
	mappings, _ := s.accessMappingRepo.GetByDurationIDWithEntitlement(ctx, tx, duration.ID)
	for _, m := range mappings {
		if m.Entitlement.RestrictionType == entity.RestrictionFrequencyLimited {
			quota := entity.NewUserEntitlementQuota(membership.ID, m.EntitlementID, m.EntitlementKey, m.UsageLimit, *membership.StartedAt, membership.ExpiredAt)
			if err := s.quotaRepo.Create(ctx, tx, quota); err != nil { return err }
		}
	}
	return nil
}

func (s *paymentTransactionService) CalculatePrice(ctx context.Context, req dto_request.CalculatePriceRequest, userID string) (dto_response.PriceCalculationResponse, error) {
	parsedUserID, _ := uuid.Parse(userID)
	plan, _ := s.planRepo.GetByID(ctx, nil, uuid.MustParse(req.PlanID))
	duration, _ := s.durationRepo.GetByID(ctx, nil, uuid.MustParse(req.DurationID))
	membership, _ := s.membershipRepo.GetByUserID(ctx, nil, parsedUserID)
	priceCalc, err := s.calculatePrice(ctx, plan, duration, &membership, entity.ChangeType(req.ChangeType), req.PromoCode)
	if err != nil { return dto_response.PriceCalculationResponse{}, err }
	return dto_response.PriceCalculationResponse{SubtotalAmount: priceCalc.SubtotalAmount, DiscountAmount: priceCalc.DiscountAmount, DurationCredit: priceCalc.DurationCredit, TotalAmount: priceCalc.TotalAmount, PlanName: string(plan.PlanName), DurationMonths: duration.DurationMonths, TokenAmount: duration.TokenAmount}, nil
}

func (s *paymentTransactionService) calculatePrice(ctx context.Context, plan entity.MembershipPlans, duration entity.PlanDuration, membership *entity.Memberships, changeType entity.ChangeType, promoCode *string) (priceCalculationResult, error) {
	res := priceCalculationResult{SubtotalAmount: duration.FinalPrice}
	if promoCode != nil && *promoCode != "" {
		discount, err := s.discountRepo.GetByCode(ctx, nil, *promoCode)
		if err == nil && discount.IsValid() { res.DiscountAmount = discount.CalculateDiscount(res.SubtotalAmount); res.DiscountID = &discount.ID }
	}
	if (changeType == entity.ChangeTypeUpgrade || changeType == entity.ChangeTypeDowngrade) && membership.DurationID != nil {
		currentDur, err := s.durationRepo.GetByID(ctx, nil, *membership.DurationID)
		if err == nil { res.DurationCredit = currentDur.CalculateCredit(membership.RemainingDays()) }
	}
	res.TotalAmount = res.SubtotalAmount - res.DiscountAmount - res.DurationCredit
	if res.TotalAmount < 0 { res.TotalAmount = 0 }
	return res, nil
}

func (s *paymentTransactionService) GetMyTransactions(ctx context.Context, userID string, req dto_request.MyTransactionFilterRequest) (dto_response.PaginatedPaymentTransactionResponse, error) {
	page, pageSize := normalizePagination(req.Page, req.PageSize)
	results, total, _ := s.paymentRepo.GetByUserIDPaginated(ctx, nil, uuid.MustParse(userID), page*pageSize, pageSize, req.Status)
	var data []dto_response.GetPaymentTransactionListResponse
	for _, t := range results { data = append(data, toListResponse(t)) }
	return dto_response.PaginatedPaymentTransactionResponse{Data: data, Total: int(total), Page: page, PageSize: pageSize, TotalPages: int(math.Ceil(float64(total) / float64(pageSize)))}, nil
}

func (s *paymentTransactionService) GetTransactionDetail(ctx context.Context, transactionID, ownerUserID string) (dto_response.GetPaymentTransactionDetailResponse, error) {
	trx, _ := s.paymentRepo.GetByTransactionID(ctx, nil, transactionID)
	return toDetailResponse(trx), nil
}

func (s *paymentTransactionService) GetAllTransactions(ctx context.Context, req dto_request.PaymentTransactionFilterRequest) (dto_response.PaginatedPaymentTransactionResponse, error) {
	page, pageSize := normalizePagination(req.Page, req.PageSize)
	results, total, _ := s.paymentRepo.GetAllPaginatedWithFilter(ctx, nil, page*pageSize, pageSize, uuid.Nil, req.Status, req.PlanName, req.Search, time.Time{}, time.Time{})
	var data []dto_response.GetPaymentTransactionListResponse
	for _, t := range results { data = append(data, toListResponse(t)) }
	return dto_response.PaginatedPaymentTransactionResponse{Data: data, Total: int(total), Page: page, PageSize: pageSize, TotalPages: int(math.Ceil(float64(total) / float64(pageSize)))}, nil
}

func (s *paymentTransactionService) CancelTransaction(ctx context.Context, transactionID string, req dto_request.CancelTransactionRequest) error {
	trx, _ := s.paymentRepo.GetByTransactionID(ctx, nil, transactionID)
	trx.Cancel(entity.CancelReasonOther, &req.Note)
	s.paymentRepo.Update(ctx, nil, trx)
	return nil
}

func (s *paymentTransactionService) SimulatePayment(ctx context.Context, transactionID string) error {
	// The simulator marks a transaction paid without money changing hands, so
	// it only exists on a development server.
	if os.Getenv("APP_MODE") != "development" {
		return myerror.RecordNotFound("transaction")
	}
	trx, err := s.paymentRepo.GetByTransactionID(ctx, nil, transactionID)
	if err != nil { return myerror.RecordNotFound("transaction") }
	if trx.PaymentStatus != entity.PaymentStatusPending { return myerror.New("transaction not pending", myerror.Error_InvalidRequest) }
	// With a Xendit test key, pay through Xendit's simulator so the real
	// webhook and status flow run; otherwise settle here.
	if s.gateway != nil && s.gateway.Configured() && trx.PaymentExternalID != "" {
		if err := s.gateway.SimulatePayment(ctx, trx.PaymentExternalID, trx.TotalAmount); err != nil { return myerror.ProcessingError(err) }
		return nil
	}
	return s.settlePaid(ctx, transactionID, time.Now().UTC(), []byte(`{"simulation": true}`))
}

// HandleXenditWebhook applies a Payments API webhook. Only a capture that
// matches the transaction's request, amount and currency activates a plan.
func (s *paymentTransactionService) HandleXenditWebhook(ctx context.Context, callbackToken string, rawBody []byte) error {
	if !xendit.VerifyToken(callbackToken) { return myerror.New("invalid callback token", myerror.Error_Unauthorized) }
	var hook xendit.Webhook
	if err := json.Unmarshal(rawBody, &hook); err != nil { return myerror.InvalidRequest(err) }
	trx, err := s.paymentRepo.GetByTransactionID(ctx, nil, hook.Data.ReferenceID)
	if err != nil { return nil } // not ours: acknowledge so Xendit stops retrying
	if trx.PaymentExternalID != "" && hook.Data.PaymentRequestID != "" && trx.PaymentExternalID != hook.Data.PaymentRequestID { return nil }

	switch hook.Event {
	case "payment.capture":
		if hook.Data.Status != xendit.StatusSucceeded { return nil }
		amount := hook.Data.RequestAmount
		for _, c := range hook.Data.Captures { if c.CaptureAmount > 0 { amount = c.CaptureAmount } }
		if int64(amount) != trx.TotalAmount || (hook.Data.Currency != "" && hook.Data.Currency != "IDR") {
			return myerror.New("amount does not match the transaction", myerror.Error_InvalidRequest)
		}
		return s.settlePaid(ctx, trx.TransactionID, hook.PaidAt(), rawBody)
	case "payment.failure":
		return s.closeUnpaid(ctx, trx.TransactionID, entity.PaymentStatusFailed, rawBody)
	case "payment_request.expiry":
		return s.closeUnpaid(ctx, trx.TransactionID, entity.PaymentStatusExpired, rawBody)
	}
	return nil
}

// SyncWithGateway asks Xendit for the state of a pending transaction, for
// when the webhook cannot reach this server (local development) or is late.
func (s *paymentTransactionService) SyncWithGateway(ctx context.Context, transactionID string) error {
	trx, err := s.paymentRepo.GetByTransactionID(ctx, nil, transactionID)
	if err != nil { return err }
	if trx.PaymentExternalID == "" || s.gateway == nil || !s.gateway.Configured() { return nil }
	switch trx.PaymentStatus {
	case entity.PaymentStatusPending, entity.PaymentStatusCanceled, entity.PaymentStatusExpired:
	default:
		return nil
	}
	pr, err := s.gateway.GetPaymentRequest(ctx, trx.PaymentExternalID)
	if err != nil { return err }
	raw, _ := json.Marshal(pr)
	switch pr.Status {
	case xendit.StatusSucceeded:
		return s.settlePaid(ctx, transactionID, time.Now().UTC(), raw)
	case xendit.StatusExpired:
		return s.closeUnpaid(ctx, transactionID, entity.PaymentStatusExpired, raw)
	case xendit.StatusFailed:
		return s.closeUnpaid(ctx, transactionID, entity.PaymentStatusFailed, raw)
	}
	return nil
}

// closeUnpaid marks a still-pending transaction failed or expired.
func (s *paymentTransactionService) closeUnpaid(ctx context.Context, transactionID string, status entity.PaymentStatus, rawBody []byte) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var trx entity.PaymentTransactions
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("transaction_id = ?", transactionID).First(&trx).Error; err != nil { return err }
		if trx.PaymentStatus != entity.PaymentStatusPending { return nil }
		if gone, err := ownerGone(tx, trx); err != nil { return err } else if gone { rawBody = nil }
		if status == entity.PaymentStatusExpired { trx.MarkExpired(rawBody) } else { trx.MarkFailed(rawBody) }
		_, err := s.paymentRepo.Update(ctx, tx, trx)
		return err
	})
}

func (s *paymentTransactionService) recordDiscountRedemption(ctx context.Context, userID uuid.UUID, transactionID, code, planName string, priceCalc priceCalculationResult) error {
	redemption := entity.NewDiscountRedemption(*priceCalc.DiscountID, userID, transactionID, code, &planName, "User", "MEMBERSHIP", priceCalc.SubtotalAmount, priceCalc.DiscountAmount, priceCalc.TotalAmount)
	s.redemptionRepo.Create(ctx, nil, redemption)
	s.discountRepo.IncrementRedemption(ctx, nil, *priceCalc.DiscountID)
	return nil
}

func toDetailResponse(t entity.PaymentTransactions) dto_response.GetPaymentTransactionDetailResponse {
	createdAt, paidAt, expiresAt, canceledAt := "", "", "", ""
	createdAt = t.CreatedAt.Format(time.RFC3339)
	if t.PaidAt != nil { paidAt = t.PaidAt.Format(time.RFC3339) }
	if t.ExpiresAt != nil { expiresAt = t.ExpiresAt.Format(time.RFC3339) }
	if t.CanceledAt != nil { canceledAt = t.CanceledAt.Format(time.RFC3339) }

	res := dto_response.GetPaymentTransactionDetailResponse{
		ID: t.ID.String(), TransactionID: t.TransactionID, UserID: t.UserID.String(), UserName: t.UserName, UserEmail: t.UserEmail,
		ChangeType: string(t.ChangeType), ToPlan: t.ToPlan, ToDurationMonths: t.ToDurationMonths,
		SubtotalAmount: t.SubtotalAmount, DiscountAmount: t.DiscountAmount, DurationCredit: t.DurationCredit, TotalAmount: t.TotalAmount,
		PromoCode: t.PromoCode, PaymentProvider: string(t.PaymentProvider), PaymentMethod: t.PaymentMethod,
		PaymentStatus: string(t.PaymentStatus), PrimaryStatus: t.PrimaryStatus, PaymentURL: t.PaymentURL, PayCode: t.PayCode,
		PaymentExternalID: t.PaymentExternalID, CreatedAt: createdAt, PaidAt: &paidAt, ExpiresAt: &expiresAt, CanceledAt: &canceledAt,
	}
	if t.FromPlan != nil { res.FromPlan = t.FromPlan }
	if t.FromDurationMonths != nil { res.FromDurationMonths = t.FromDurationMonths }
	if t.CancelReason != nil { cr := string(*t.CancelReason); res.CancelReason = &cr }
	if t.CancelNote != nil { res.CancelNote = t.CancelNote }
	return res
}

func toListResponse(t entity.PaymentTransactions) dto_response.GetPaymentTransactionListResponse {
	createdAt, paidAt, expiresAt := "", "", ""
	createdAt = t.CreatedAt.Format(time.RFC3339)
	if t.PaidAt != nil { paidAt = t.PaidAt.Format(time.RFC3339) }
	if t.ExpiresAt != nil { expiresAt = t.ExpiresAt.Format(time.RFC3339) }

	return dto_response.GetPaymentTransactionListResponse{
		ID: t.ID.String(), TransactionID: t.TransactionID, UserID: t.UserID.String(), UserName: t.UserName, UserEmail: t.UserEmail,
		ToPlan: t.ToPlan, ToDurationMonths: t.ToDurationMonths, ChangeType: string(t.ChangeType),
		TotalAmount: t.TotalAmount, PaymentMethod: t.PaymentMethod, PaymentStatus: string(t.PaymentStatus),
		PrimaryStatus: t.PrimaryStatus, CreatedAt: createdAt, PaidAt: &paidAt, ExpiresAt: &expiresAt,
		PaymentURL: t.PaymentURL, PayCode: t.PayCode,
	}
}

func normalizePagination(page, pageSize int) (int, int) {
	if page < 0 { page = 0 }
	if pageSize <= 0 { pageSize = 20 }
	return page, pageSize
}

// creditTopup adds bought tokens to the wallet (they do not expire) and
// records the top-up for the admin views. No plan changes and no points.
func creditTopup(tx *gorm.DB, trx entity.PaymentTransactions, paidAt time.Time) error {
	ledger, err := creditBoughtTokens(tx, trx)
	if err != nil { return err }
	// The membership mirrors the balance for /my/membership.
	if err := tx.Model(&entity.Memberships{}).Where("user_id = ?", trx.UserID).
		Update("current_token_balance", gorm.Expr("current_token_balance + ?", trx.TokenTopupAmount)).Error; err != nil {
		return fmt.Errorf("failed update membership balance: %v", err)
	}

	kind := entity.TopupTypeCustom
	if trx.TokenBundlePackageID != nil { kind = entity.TopupTypeBundle }
	provider := string(entity.PaymentProviderXendit)
	paid := paidAt.UTC()
	topup := entity.TopupTransaction{UserID: trx.UserID, Type: kind, BundlePackageID: trx.TokenBundlePackageID, TokenAmount: trx.TokenTopupAmount,
		TotalPriceRp: trx.TokenTopupPrice - trx.TokenDiscountAmount, Status: entity.TopupStatusSuccess, InvoiceID: trx.TransactionID, Provider: &provider,
		PaidAt: &paid, LedgerID: &ledger.ID, Metadata: entity.TopupMetadata{"payment_method": trx.PaymentMethod, "admin_fee": trx.AdminFee}}
	if err := tx.Omit(clause.Associations).Create(&topup).Error; err != nil { return fmt.Errorf("failed record topup: %v", err) }
	return nil
}

// recordPromoUse counts the transaction's promo now that it is paid: the
// promo's quota is used only by paid transactions (user's decision,
// 2026-12-28). A promo deleted since checkout is not counted.
func recordPromoUse(tx *gorm.DB, trx entity.PaymentTransactions) error {
	if trx.PromoCode == nil || trx.DiscountAmount == 0 { return nil }
	var d entity.Discounts
	err := tx.Where("UPPER(code) = ?", strings.ToUpper(*trx.PromoCode)).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) { return nil }
	if err != nil { return fmt.Errorf("failed find promo: %v", err) }
	var plan *string
	if trx.ChangeType != entity.ChangeTypeTokenTopup { p := trx.ToPlan; plan = &p }
	r := entity.NewDiscountRedemption(d.ID, trx.UserID, trx.TransactionID, d.Code, plan, trx.UserName, string(d.AppliesTo),
		trx.SubtotalAmount, trx.DiscountAmount, trx.SubtotalAmount-trx.DiscountAmount)
	if err := tx.Omit(clause.Associations).Create(&r).Error; err != nil { return fmt.Errorf("failed record promo use: %v", err) }
	if err := tx.Model(&entity.Discounts{}).Where("id = ?", d.ID).
		Update("current_redemptions", gorm.Expr("current_redemptions + 1")).Error; err != nil {
		return fmt.Errorf("failed count promo use: %v", err)
	}
	return nil
}

// creditBoughtTokens adds the transaction's bought tokens to the wallet,
// with a ledger entry. They do not expire.
func creditBoughtTokens(tx *gorm.DB, trx entity.PaymentTransactions) (entity.TokenLedger, error) {
	if err := tx.Exec(`INSERT INTO token_wallet (user_id, balance, updated_at) VALUES (?, 0, now()) ON CONFLICT (user_id) DO NOTHING`, trx.UserID).Error; err != nil {
		return entity.TokenLedger{}, fmt.Errorf("failed create wallet: %v", err)
	}
	var wallet entity.TokenWallet
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", trx.UserID).First(&wallet).Error; err != nil {
		return entity.TokenLedger{}, fmt.Errorf("failed lock wallet: %v", err)
	}
	ref := trx.ID
	ledger := entity.TokenLedger{WalletID: wallet.ID, Direction: entity.DirectionIN, Amount: trx.TokenTopupAmount, BalanceBefore: wallet.Balance,
		BalanceAfter: wallet.Balance + trx.TokenTopupAmount, SourceType: entity.SourceTypeTopup, ReferenceID: &ref,
		Description: fmt.Sprintf("Beli %d token", trx.TokenTopupAmount), Metadata: entity.TokenLedgerMetadata{"transaction_id": trx.TransactionID}}
	if err := tx.Omit(clause.Associations).Create(&ledger).Error; err != nil { return entity.TokenLedger{}, fmt.Errorf("failed create ledger: %v", err) }
	if err := tx.Model(&wallet).Updates(map[string]any{"balance": ledger.BalanceAfter, "updated_at": gorm.Expr("now()")}).Error; err != nil {
		return entity.TokenLedger{}, fmt.Errorf("failed add balance: %v", err)
	}
	return ledger, nil
}
