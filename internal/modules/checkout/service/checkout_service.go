package service

import (
	mylog "rextra-backend/internal/pkg/logger"
	"os"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/checkout/repository"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/pkg/xendit"
	"rextra-backend/internal/utils"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

type (
	// PaymentSettler asks the gateway for a payment's state and applies it.
	PaymentSettler interface {
		SyncWithGateway(ctx context.Context, transactionID string) error
	}

	CheckoutService interface {
		Prepare(ctx context.Context, userID uuid.UUID, req dto_request.CheckoutPrepareRequest) (dto_response.CheckoutPrepareResponse, error)
		Calculate(ctx context.Context, userID uuid.UUID, req dto_request.CheckoutCalculateRequest) (dto_response.CheckoutCalculateResponse, error)
		Initiate(ctx context.Context, userID uuid.UUID, req dto_request.CheckoutInitiateRequest) (dto_response.CheckoutInitiateResponse, error)
		Repeat(ctx context.Context, userID uuid.UUID, transactionID string) (dto_response.CheckoutRepeatResponse, error)
		Cancel(ctx context.Context, userID uuid.UUID, transactionID string, req dto_request.CheckoutCancelRequest) error
		GetTransaction(ctx context.Context, userID uuid.UUID, transactionID string) (dto_response.MyTransactionDetailResponse, error)
		GetTransactions(ctx context.Context, userID uuid.UUID, req dto_request.MyTransactionFilterRequest) ([]dto_response.MyTransactionListResponse, int64, error)
		GetPaymentChannels(ctx context.Context) ([]dto_response.PaymentChannelResponse, error)
		TopupOptions(ctx context.Context) (dto_response.TokenTopupOptionsResponse, error)
		InitiateTopup(ctx context.Context, userID uuid.UUID, req dto_request.TokenTopupRequest) (dto_response.CheckoutInitiateResponse, error)
		CalculateTopup(ctx context.Context, userID uuid.UUID, req dto_request.TokenTopupCalculateRequest) (dto_response.TokenTopupCalculateResponse, error)
		ListPromos(ctx context.Context, userID uuid.UUID, req dto_request.PromoListRequest) ([]dto_response.PromoInfo, error)
		Invoice(ctx context.Context, userID uuid.UUID, transactionID string) ([]byte, string, error)
		InvoiceLink(ctx context.Context, userID uuid.UUID, transactionID string) (dto_response.InvoiceLinkResponse, error)
		InvoiceByToken(ctx context.Context, token string) ([]byte, string, error)
		EmailInvoice(ctx context.Context, userID uuid.UUID, transactionID string) (string, error)
	}

	checkoutService struct {
		repo         repository.CheckoutRepository
		planRepo     PlanRepository
		userRepo     UserRepository
		gateway      xendit.Client
		settler      PaymentSettler
		db           *gorm.DB
	}
)

func NewCheckoutService(
	repo repository.CheckoutRepository,
	planRepo PlanRepository,
	userRepo UserRepository,
	gateway xendit.Client,
	settler PaymentSettler,
	db *gorm.DB,
) CheckoutService {
	return &checkoutService{
		repo:         repo,
		planRepo:     planRepo,
		userRepo:     userRepo,
		gateway:      gateway,
		settler:      settler,
		db:           db,
	}
}

var tierRank = map[entity.PlanName]int{
	entity.PlanName(entity.PLANSTARTER):  0,
	entity.PlanName(entity.PLANSTANDARD): 0,
	entity.PlanName(entity.PLANBASIC):    1,
	entity.PlanName(entity.PLANPLUS):      2,
	entity.PlanName(entity.PLANMAX):      3,
}

func (s *checkoutService) Prepare(ctx context.Context, userID uuid.UUID, req dto_request.CheckoutPrepareRequest) (dto_response.CheckoutPrepareResponse, error) {
	parsedPlanID, err := uuid.Parse(req.PlanID)
	if err != nil { return dto_response.CheckoutPrepareResponse{}, myerror.InvalidRequest(err) }

	plan, err := s.planRepo.GetByIDWithDurations(ctx, nil, parsedPlanID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return dto_response.CheckoutPrepareResponse{}, myerror.RecordNotFound("membership plan") }
		return dto_response.CheckoutPrepareResponse{}, myerror.DatabaseError(err)
	}

	var membershipInfo *dto_response.CheckoutMembershipInfo
	membership, err := s.repo.GetMembershipByUserID(ctx, nil, userID)
	if err == nil {
		changeType := entity.ChangeType(req.ChangeType)
		if changeType == entity.ChangeTypeUpgrade || changeType == entity.ChangeTypeDowngrade {
			currentRank := tierRank[membership.PlanName]
			targetRank := tierRank[plan.PlanName]
			if changeType == entity.ChangeTypeUpgrade && targetRank <= currentRank {
				return dto_response.CheckoutPrepareResponse{}, myerror.New(fmt.Sprintf("UPGRADE membutuhkan plan tujuan lebih tinggi dari %s", membership.PlanName), myerror.Error_InvalidRequest)
			}
			if changeType == entity.ChangeTypeDowngrade && targetRank >= currentRank {
				return dto_response.CheckoutPrepareResponse{}, myerror.New(fmt.Sprintf("DOWNGRADE membutuhkan plan tujuan lebih rendah dari %s", membership.PlanName), myerror.Error_InvalidRequest)
			}
		}

		if membership.IsActive && membership.Duration != nil {
			remainingDays := membership.RemainingDays()
			estimatedCredit := membership.Duration.CalculateCredit(remainingDays)
			durationMonths := 0
			if membership.DurationMonths != nil { durationMonths = *membership.DurationMonths }
			membershipInfo = &dto_response.CheckoutMembershipInfo{
				PlanName: string(membership.PlanName), DurationMonths: durationMonths, RemainingDays: remainingDays, EstimatedCredit: estimatedCredit,
			}
		}
	}

	bundles, err := s.repo.GetActiveTokenBundles(ctx, nil)
	if err != nil { return dto_response.CheckoutPrepareResponse{}, myerror.DatabaseError(err) }

	planInfo := dto_response.CheckoutPlanInfo{
		ID: plan.ID.String(), PlanName: string(plan.PlanName), TierLabel: plan.TierLabel, EmblemKey: plan.EmblemKey, DurationMode: string(plan.DurationMode),
	}
	for _, d := range plan.PlanDurations {
		if !d.IsActive { continue }
		pricePerMonth := d.FinalPrice
		if d.DurationMonths > 1 { pricePerMonth = int64(math.Round(float64(d.FinalPrice) / float64(d.DurationMonths))) }
		planInfo.Durations = append(planInfo.Durations, dto_response.CheckoutDurationInfo{
			ID: d.ID.String(), DurationMonths: d.DurationMonths, Price: d.Price, FinalPrice: d.FinalPrice, DiscountPct: d.DiscountPct, PricePerMonth: pricePerMonth,
		})
	}

	var tokenBundleInfos []dto_response.CheckoutTokenBundleInfo
	for _, b := range bundles {
		label := ""; if b.Label != nil { label = *b.Label }
		tokenBundleInfos = append(tokenBundleInfos, dto_response.CheckoutTokenBundleInfo{
			ID: b.ID.String(), Name: b.Name, TokenAmount: b.TokenAmount, PriceRp: b.PriceRp, Label: label,
		})
	}

	// The promo row counts the public promos usable for the plan; its
	// cheapest duration stands for the plan until one is picked.
	purchase := promoPurchase{PlanName: string(plan.PlanName)}
	for _, d := range plan.PlanDurations {
		if d.IsActive && (purchase.MembershipPrice == 0 || d.FinalPrice < purchase.MembershipPrice) {
			purchase.MembershipPrice = d.FinalPrice
		}
	}
	promos, err := s.promoInfos(ctx, userID, purchase)
	if err != nil { return dto_response.CheckoutPrepareResponse{}, err }
	voucherCount := 0
	eligibleDiscounts := []dto_response.CheckoutDiscountInfo{}
	for _, p := range promos {
		if !p.Eligible { continue }
		voucherCount++
		eligibleDiscounts = append(eligibleDiscounts, dto_response.CheckoutDiscountInfo{
			Code: p.Code, Name: p.Name, Description: p.Description, DiscountType: p.DiscountType, Value: p.Value,
		})
	}

	return dto_response.CheckoutPrepareResponse{
		Plan: planInfo, CurrentMembership: membershipInfo, EligibleVoucherCount: voucherCount,
		EligibleDiscounts: eligibleDiscounts, TokenBundles: tokenBundleInfos,
	}, nil
}

func (s *checkoutService) Calculate(ctx context.Context, userID uuid.UUID, req dto_request.CheckoutCalculateRequest) (dto_response.CheckoutCalculateResponse, error) {
	parsedDurationID, err := uuid.Parse(req.DurationID)
	if err != nil { return dto_response.CheckoutCalculateResponse{}, myerror.InvalidRequest(err) }

	planDuration, err := s.repo.GetPlanDurationByID(ctx, nil, parsedDurationID)
	if err != nil { return dto_response.CheckoutCalculateResponse{}, myerror.RecordNotFound("plan duration") }

	membershipPrice := planDuration.FinalPrice
	var tokenPrice int64
	if req.TokenBundlePackageID != nil && *req.TokenBundlePackageID != "" {
		parsedBundleID, err := uuid.Parse(*req.TokenBundlePackageID)
		if err != nil { return dto_response.CheckoutCalculateResponse{}, myerror.InvalidRequest(err) }
		bundle, err := s.repo.GetTokenBundleByID(ctx, nil, parsedBundleID)
		if err != nil { return dto_response.CheckoutCalculateResponse{}, myerror.RecordNotFound("token bundle") }
		tokenPrice = bundle.PriceRp
	}

	subtotal := membershipPrice + tokenPrice
	var discountAmount int64
	promoApplied, promoErrMsg, promoCode := false, "", ""
	if req.PromoCode != nil && strings.TrimSpace(*req.PromoCode) != "" {
		q, msg, err := applyPromo(s.db.WithContext(ctx), userID, *req.PromoCode,
			promoPurchase{PlanName: string(planDuration.Plan.PlanName), MembershipPrice: membershipPrice, TokenPrice: tokenPrice})
		if err != nil { return dto_response.CheckoutCalculateResponse{}, myerror.DatabaseError(err) }
		if msg != "" { promoErrMsg = msg } else { discountAmount = q.Amount; promoApplied = true; promoCode = q.Promo.Code }
	}

	// The server decides what the purchase is and, for a plan switch, the
	// credit; the client's change_type and use_credit are not trusted.
	quote, err := QuoteChange(ctx, s.db, userID, planDuration, time.Now().UTC())
	if errors.Is(err, ErrCreditCoversPrice) { return dto_response.CheckoutCalculateResponse{}, myerror.New(err.Error(), myerror.Error_InvalidRequest) }
	if err != nil { return dto_response.CheckoutCalculateResponse{}, myerror.DatabaseError(err) }
	durationCredit := quote.Credit
	remainingDays := quote.RemainingDays
	creditAvailable := quote.Credit

	total := subtotal - discountAmount - durationCredit
	if total < 0 { total = 0 }

	return dto_response.CheckoutCalculateResponse{
		MembershipPrice: membershipPrice, TokenPrice: tokenPrice, SubtotalAmount: subtotal, DiscountAmount: discountAmount,
		DurationCredit: durationCredit, TotalAmount: total, PromoApplied: promoApplied, PromoCode: promoCode,
		PromoErrMsg: promoErrMsg, RemainingDays: remainingDays, CreditAvailable: creditAvailable,
	}, nil
}

func (s *checkoutService) Initiate(ctx context.Context, userID uuid.UUID, req dto_request.CheckoutInitiateRequest) (dto_response.CheckoutInitiateResponse, error) {
	parsedDurationID, err := uuid.Parse(req.DurationID)
	if err != nil { return dto_response.CheckoutInitiateResponse{}, myerror.InvalidRequest(err) }
	parsedPlanID, err := uuid.Parse(req.PlanID)
	if err != nil { return dto_response.CheckoutInitiateResponse{}, myerror.InvalidRequest(err) }

	existingPending, err := s.repo.GetPendingTransactionByUserID(ctx, nil, userID)
	if err == nil { return dto_response.CheckoutInitiateResponse{}, &ErrPendingTransactionExists{TransactionID: existingPending.TransactionID} }

	planDuration, err := s.repo.GetPlanDurationByID(ctx, nil, parsedDurationID)
	if err != nil || !planDuration.IsActive { return dto_response.CheckoutInitiateResponse{}, myerror.RecordNotFound("plan duration") }
	if planDuration.PlanID != parsedPlanID { return dto_response.CheckoutInitiateResponse{}, myerror.InvalidRequest(fmt.Errorf("duration does not belong to this plan")) }

	// A new account has no membership row until it is first read or paid;
	// the payment creates it.
	membership, err := s.repo.GetMembershipByUserID(ctx, nil, userID)
	hasMembership := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) { return dto_response.CheckoutInitiateResponse{}, myerror.DatabaseError(err) }

	quote, err := QuoteChange(ctx, s.db, userID, planDuration, time.Now().UTC())
	if errors.Is(err, ErrCreditCoversPrice) { return dto_response.CheckoutInitiateResponse{}, myerror.New(err.Error(), myerror.Error_InvalidRequest) }
	if err != nil { return dto_response.CheckoutInitiateResponse{}, myerror.DatabaseError(err) }
	changeType := quote.ChangeType

	membershipPrice := planDuration.FinalPrice
	var tokenBundlePackageID *uuid.UUID
	var tokenTopupAmount int64
	var tokenTopupPrice int64
	if req.TokenBundlePackageID != nil && *req.TokenBundlePackageID != "" {
		parsedBundleID, err := uuid.Parse(*req.TokenBundlePackageID)
		if err != nil { return dto_response.CheckoutInitiateResponse{}, myerror.InvalidRequest(err) }
		bundle, err := s.repo.GetTokenBundleByID(ctx, nil, parsedBundleID)
		if err != nil { return dto_response.CheckoutInitiateResponse{}, myerror.RecordNotFound("token bundle") }
		tokenBundlePackageID = &parsedBundleID
		tokenTopupAmount = bundle.TokenAmount
		tokenTopupPrice = bundle.PriceRp
	}

	subtotal := membershipPrice + tokenTopupPrice
	promo, appliedPromoCode, err := promoForPayment(s.db.WithContext(ctx), userID, req.PromoCode,
		promoPurchase{PlanName: string(planDuration.Plan.PlanName), MembershipPrice: membershipPrice, TokenPrice: tokenTopupPrice})
	if err != nil { return dto_response.CheckoutInitiateResponse{}, err }
	discountAmount := promo.Amount

	durationCredit := quote.Credit

	total := subtotal - discountAmount - durationCredit
	if total < 0 { total = 0 }

	items := buildItemsJSON(planDuration, tokenBundlePackageID, tokenTopupAmount, tokenTopupPrice, changeType, membership)
	transactionID := utils.GenerateTransactionID()

	user, err := s.userRepo.GetByID(ctx, nil, userID)
	if err != nil { return dto_response.CheckoutInitiateResponse{}, myerror.DatabaseError(err) }

	amount := total + AdminFee
	channel, mobileNumber, err := s.paymentChannel(req.PaymentMethod, req.PhoneNumber, amount)
	if err != nil { return dto_response.CheckoutInitiateResponse{}, err }

	merchantRef := transactionID
	expiresAt := paymentExpiry()

	var fromPlan *string
	var fromDurationMonths *int
	var membershipID *uuid.UUID
	if hasMembership { membershipID = &membership.ID }
	if hasMembership && membership.IsActive && membership.PlanName != entity.PlanName(entity.PLANSTARTER) {
		fp := string(membership.PlanName); fromPlan = &fp
		fromDurationMonths = membership.DurationMonths
	}

	newTrx := entity.NewPaymentTransaction(
		transactionID, userID, membershipID, changeType, fromPlan, string(planDuration.Plan.PlanName), fromDurationMonths, planDuration.DurationMonths,
		&parsedPlanID, &parsedDurationID, tokenBundlePackageID, tokenTopupAmount, tokenTopupPrice, subtotal, discountAmount, durationCredit, AdminFee, amount,
		appliedPromoCode, req.PaymentMethod, merchantRef, user.Fullname, user.Email, items, &expiresAt,
	)
	newTrx.TokenDiscountAmount = promo.TokenPart
	_, res, err := s.startPayment(ctx, newTrx, channel, mobileNumber,
		fmt.Sprintf("REXTRA Club %s %d bulan", planDuration.Plan.PlanName, planDuration.DurationMonths))
	if err != nil { return dto_response.CheckoutInitiateResponse{}, err }
	return res, nil
}

// paymentChannel checks the chosen method for this amount (admin fee
// included) and, for OVO, the mobile number the bill goes to.
func (s *checkoutService) paymentChannel(method string, phone *string, amount int64) (xendit.Channel, string, error) {
	channel, ok := xendit.FindChannel(method)
	if !ok { return xendit.Channel{}, "", myerror.New("metode pembayaran tidak tersedia", myerror.Error_InvalidRequest) }
	var mobileNumber string
	if channel.NeedsPhone() {
		p := ""
		if phone != nil { p = *phone }
		var err error
		if mobileNumber, err = xendit.NormalizeMobileNumber(p); err != nil {
			return xendit.Channel{}, "", myerror.New(fmt.Sprintf("masukkan nomor HP %s yang valid, contoh 081234567890", channel.Name), myerror.Error_InvalidRequest)
		}
	}
	if amount < channel.Min || amount > channel.Max {
		return xendit.Channel{}, "", myerror.New(fmt.Sprintf("%s hanya untuk pembayaran Rp%d sampai Rp%d", channel.Name, channel.Min, channel.Max), myerror.Error_InvalidRequest)
	}
	if s.gateway == nil || !s.gateway.Configured() { return xendit.Channel{}, "", myerror.New("pembayaran belum tersedia, coba lagi nanti", myerror.SystemError) }
	return channel, mobileNumber, nil
}

// paymentExpiry: e-wallets close sooner on Xendit's side (ShopeePay 30 min,
// OVO 15); the expiry Xendit reports replaces this one.
func paymentExpiry() time.Time { return time.Now().UTC().Add(6 * time.Hour) }

// startPayment saves the pending row, then asks Xendit for the bill: a
// payment request never exists without our record of it.
func (s *checkoutService) startPayment(ctx context.Context, trx entity.PaymentTransactions, channel xendit.Channel, mobileNumber, description string) (entity.PaymentTransactions, dto_response.CheckoutInitiateResponse, error) {
	none := dto_response.CheckoutInitiateResponse{}
	created, err := s.repo.CreateTransaction(ctx, nil, trx)
	if err != nil { return created, none, myerror.DatabaseError(err) }

	var expiresAt time.Time
	if created.ExpiresAt != nil { expiresAt = *created.ExpiresAt }
	pr, err := s.gateway.CreatePaymentRequest(ctx, xendit.CreateRequest{
		ReferenceID: created.TransactionID, Amount: created.TotalAmount, Channel: channel, CustomerName: created.UserName,
		Description: description, ExpiresAt: expiresAt, ReturnURL: returnURL(), MobileNumber: mobileNumber,
	})
	if err != nil {
		// Xendit's own reason (e.g. a key without permission), never the key.
		mylog.Errorf("xendit create payment request %s: %v", created.TransactionID, err)
		created.MarkFailed([]byte(fmt.Sprintf(`{"error": %q}`, err.Error())))
		_, _ = s.repo.UpdateTransaction(ctx, nil, created)
		return created, none, myerror.New("gagal membuat tagihan pembayaran, coba lagi", myerror.SystemError)
	}
	created.SetGatewayResponse(pr.ID, pr.VANumber(), pr.QRString(), pr.CheckoutURL(), pr.ExpiresAt())
	if _, err := s.repo.UpdateTransaction(ctx, nil, created); err != nil { return created, none, myerror.DatabaseError(err) }

	res := dto_response.CheckoutInitiateResponse{TransactionID: created.TransactionID, PaymentURL: pr.CheckoutURL(), PayCode: pr.VANumber(), QrString: pr.QRString(), TotalAmount: created.TotalAmount}
	if created.ExpiresAt != nil { res.ExpiresAt = created.ExpiresAt.Format(time.RFC3339) }
	return created, res, nil
}


// returnURL is where an e-wallet sends the user after paying.
func returnURL() string {
	if u := os.Getenv("XENDIT_RETURN_URL"); u != "" { return u }
	return strings.TrimRight(os.Getenv("APP_URL"), "/") + "/payment/finish"
}

func (s *checkoutService) Repeat(ctx context.Context, userID uuid.UUID, transactionID string) (dto_response.CheckoutRepeatResponse, error) {
	trx, err := s.repo.GetTransactionByTransactionID(ctx, nil, transactionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return dto_response.CheckoutRepeatResponse{}, myerror.RecordNotFound("transaksi") }
		return dto_response.CheckoutRepeatResponse{}, myerror.DatabaseError(err)
	}
	if trx.UserID != userID { return dto_response.CheckoutRepeatResponse{}, myerror.RecordNotFound("transaksi") }
	if trx.PaymentStatus != entity.PaymentStatusCanceled && trx.PaymentStatus != entity.PaymentStatusFailed && trx.PaymentStatus != entity.PaymentStatusExpired {
		return dto_response.CheckoutRepeatResponse{}, myerror.New("hanya transaksi yang dibatalkan atau gagal yang bisa diulangi", myerror.Error_InvalidRequest)
	}

	res := dto_response.CheckoutRepeatResponse{ChangeType: string(trx.ChangeType), TokenAmount: trx.TokenTopupAmount, BundleAvailable: true}
	db := s.db.WithContext(ctx)
	if trx.PlanID != nil { id := trx.PlanID.String(); res.PlanID = &id }
	if trx.DurationID != nil { id := trx.DurationID.String(); res.DurationID = &id }
	if trx.PlanID != nil && trx.DurationID != nil {
		var sold int64
		if err := db.Model(&entity.PlanDuration{}).
			Joins("JOIN membership_plans ON membership_plans.id = plan_durations.plan_id").
			Where("plan_durations.id = ? AND plan_durations.plan_id = ? AND plan_durations.is_active AND membership_plans.status = ?", *trx.DurationID, *trx.PlanID, entity.PlanStatusActive).
			Count(&sold).Error; err != nil { return dto_response.CheckoutRepeatResponse{}, myerror.DatabaseError(err) }
		res.PlanAvailable = sold > 0
	}
	if trx.TokenBundlePackageID != nil {
		var sold int64
		if err := db.Model(&entity.TokenBundlePackage{}).Where("id = ? AND is_active", *trx.TokenBundlePackageID).Count(&sold).Error; err != nil {
			return dto_response.CheckoutRepeatResponse{}, myerror.DatabaseError(err)
		}
		if sold > 0 { id := trx.TokenBundlePackageID.String(); res.TokenBundlePackageID = &id } else { res.BundleAvailable = false }
	}
	if waiting, err := s.repo.GetPendingTransactionByUserID(ctx, nil, userID); err == nil {
		res.PendingTransactionID = waiting.TransactionID
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return dto_response.CheckoutRepeatResponse{}, myerror.DatabaseError(err)
	}

	if trx.PromoCode != nil {
		purchase := promoPurchase{PlanName: trx.ToPlan, MembershipPrice: trx.SubtotalAmount - trx.TokenTopupPrice, TokenPrice: trx.TokenTopupPrice}
		_, msg, err := applyPromo(s.db.WithContext(ctx), userID, *trx.PromoCode, purchase)
		if err != nil { return dto_response.CheckoutRepeatResponse{}, myerror.DatabaseError(err) }
		if msg != "" { res.PromoExpired = true } else { res.PromoCode = trx.PromoCode }
	}
	return res, nil
}

func (s *checkoutService) Cancel(ctx context.Context, userID uuid.UUID, transactionID string, req dto_request.CheckoutCancelRequest) error {
	if req.CancelReason == string(entity.CancelReasonOther) {
		if req.CancelNote == nil || len(*req.CancelNote) < 5 { return myerror.New("cancel_note wajib diisi minimal 5 karakter jika alasan adalah OTHER", myerror.Error_InvalidRequest) }
	}
	trx, err := s.repo.GetTransactionByTransactionID(ctx, nil, transactionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return myerror.RecordNotFound("transaksi") }
		return myerror.DatabaseError(err)
	}
	if trx.UserID != userID { return myerror.RecordNotFound("transaksi") }

	// Already paid at Xendit: activate instead of cancelling.
	if s.settler != nil { _ = s.settler.SyncWithGateway(ctx, transactionID) }
	if trx, err = s.repo.GetTransactionByTransactionID(ctx, nil, transactionID); err != nil { return myerror.DatabaseError(err) }
	if trx.PaymentStatus == entity.PaymentStatusPaid { return myerror.New("pembayaran ini sudah berhasil", myerror.Error_InvalidRequest) }

	reason := entity.CancelReason(req.CancelReason)
	if err := trx.Cancel(reason, req.CancelNote); err != nil { return myerror.New(err.Error(), myerror.Error_InvalidRequest) }
	if _, err := s.repo.UpdateTransaction(ctx, nil, trx); err != nil { return myerror.DatabaseError(err) }
	// Close it at Xendit too. If it is paid in between, the webhook still
	// activates the plan.
	if s.gateway != nil && s.gateway.Configured() && trx.PaymentExternalID != "" {
		_, _ = s.gateway.CancelPaymentRequest(ctx, trx.PaymentExternalID)
	}
	return nil
}

func (s *checkoutService) GetTransaction(ctx context.Context, userID uuid.UUID, transactionID string) (dto_response.MyTransactionDetailResponse, error) {
	trx, err := s.repo.GetTransactionByTransactionID(ctx, nil, transactionID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) { return dto_response.MyTransactionDetailResponse{}, myerror.RecordNotFound("transaksi") }
		return dto_response.MyTransactionDetailResponse{}, myerror.DatabaseError(err)
	}
	if trx.UserID != userID { return dto_response.MyTransactionDetailResponse{}, myerror.RecordNotFound("transaksi") }
	// "Cek status": ask Xendit, since its webhook may not reach this server.
	if trx.PaymentStatus == entity.PaymentStatusPending && s.settler != nil {
		if err := s.settler.SyncWithGateway(ctx, transactionID); err == nil {
			if fresh, err := s.repo.GetTransactionByTransactionID(ctx, nil, transactionID); err == nil { trx = fresh }
		}
	}
	return toTransactionDetailResponse(trx), nil
}

// maxHistorySpan is the longest period Riwayat Transaksi shows at once (user's
// decision, 2026-12-31).
const maxHistorySpan = 31*24*time.Hour + time.Hour // an hour for a clock change

func (s *checkoutService) GetTransactions(ctx context.Context, userID uuid.UUID, req dto_request.MyTransactionFilterRequest) ([]dto_response.MyTransactionListResponse, int64, error) {
	if req.From.IsZero() != req.To.IsZero() || req.To.Before(req.From) || req.To.Sub(req.From) > maxHistorySpan {
		return nil, 0, myerror.New("Rentang tanggal paling lama 31 hari.", myerror.Error_InvalidRequest)
	}
	pageSize := req.PageSize; if pageSize == 0 { pageSize = 20 }
	filter := repository.GetTransactionsFilter{From: req.From, To: req.To, Page: req.Page, PageSize: pageSize, Status: req.Status, Category: req.Category, Search: req.Search, State: req.State}
	trxs, total, err := s.repo.GetTransactionsByUserID(ctx, nil, userID, filter)
	if err != nil { return nil, 0, myerror.DatabaseError(err) }
	var res []dto_response.MyTransactionListResponse
	for _, t := range trxs { res = append(res, toTransactionListResponse(t)) }
	return res, total, nil
}

// AdminFee is added to every payment, whatever the method (user's decision,
// 2026-12-28).
const AdminFee int64 = 3500

func (s *checkoutService) GetPaymentChannels(ctx context.Context) ([]dto_response.PaymentChannelResponse, error) {
	if s.gateway == nil || !s.gateway.Configured() { return []dto_response.PaymentChannelResponse{}, nil }
	res := make([]dto_response.PaymentChannelResponse, 0, len(xendit.Channels))
	for _, ch := range xendit.Channels {
		res = append(res, dto_response.PaymentChannelResponse{Code: ch.Code, Name: ch.Name, Group: ch.Group, AdminFee: AdminFee, MinAmount: ch.Min, MaxAmount: ch.Max, NeedsPhone: ch.NeedsPhone()})
	}
	return res, nil
}

func validateChangeType(changeType entity.ChangeType, membership entity.Memberships) error {
	isFreePlan := membership.PlanName == entity.PlanNameStarter || membership.PlanName == entity.PlanNameStandard || !membership.IsActive
	isExpired := membership.ExpiredAt != nil && time.Now().After(*membership.ExpiredAt)
	switch changeType {
	case entity.ChangeTypeNewPurchase:
		if membership.IsActive && !isFreePlan && !isExpired { return fmt.Errorf("kamu masih memiliki membership aktif, gunakan RENEWAL/UPGRADE/DOWNGRADE") }
	case entity.ChangeTypeRenewal, entity.ChangeTypeUpgrade, entity.ChangeTypeDowngrade:
		if isFreePlan || isExpired { return fmt.Errorf("kamu belum memiliki membership aktif, gunakan PEMBELIAN_BARU") }
	}
	return nil
}

func buildItemsJSON(planDuration entity.PlanDuration, tokenBundleID *uuid.UUID, tokenAmount int64, tokenPrice int64, changeType entity.ChangeType, membership entity.Memberships) datatypes.JSON {
	type item struct {
		Type string `json:"type"`; Name string `json:"name"`; Description string `json:"description"`; Price int64 `json:"price"`; Quantity int `json:"quantity"`; Subtotal int64 `json:"subtotal"`; TokenAmount int64 `json:"token_amount,omitempty"`; BundlePackageID string `json:"bundle_package_id,omitempty"`
	}
	planName := ""; if planDuration.Plan != nil { planName = string(planDuration.Plan.PlanName) }
	membershipName := fmt.Sprintf("REXTRA Club %s", planName)
	membershipDesc := fmt.Sprintf("Durasi %d bulan", planDuration.DurationMonths)
	switch changeType {
	case entity.ChangeTypeUpgrade: membershipName = fmt.Sprintf("Upgrade Membership — %s → %s", membership.PlanName, planName)
	case entity.ChangeTypeDowngrade: membershipName = fmt.Sprintf("Downgrade Membership — %s → %s", membership.PlanName, planName)
	case entity.ChangeTypeRenewal: membershipName = fmt.Sprintf("Perpanjang Membership — REXTRA Club %s", planName)
	}
	items := []item{{Type: "membership", Name: membershipName, Description: membershipDesc, Price: planDuration.FinalPrice, Quantity: 1, Subtotal: planDuration.FinalPrice}}
	if tokenBundleID != nil && tokenAmount > 0 {
		items = append(items, item{Type: "token_addon", Name: "Top up REXTRA Token", Description: fmt.Sprintf("%d token", tokenAmount), Price: tokenPrice, Quantity: 1, Subtotal: tokenPrice, TokenAmount: tokenAmount, BundlePackageID: tokenBundleID.String()})
	}
	b, _ := json.Marshal(items); return datatypes.JSON(b)
}


func toTransactionDetailResponse(t entity.PaymentTransactions) dto_response.MyTransactionDetailResponse {
	res := dto_response.MyTransactionDetailResponse{
		ID: t.ID.String(), TransactionID: t.TransactionID, ChangeType: string(t.ChangeType), ToPlan: t.ToPlan, ToDuration: t.ToDurationMonths,
		PrimaryStatus: t.PrimaryStatus, PaymentStatus: string(t.PaymentStatus), SubtotalAmount: t.SubtotalAmount, DiscountAmount: t.DiscountAmount,
		DurationCredit: t.DurationCredit, AdminFee: t.AdminFee, TotalAmount: t.TotalAmount, IsCancellable: t.IsCancellableByUser(),
		IsRepeatable: t.PaymentStatus == entity.PaymentStatusCanceled || t.PaymentStatus == entity.PaymentStatusFailed || t.PaymentStatus == entity.PaymentStatusExpired,
		CreatedAt: t.CreatedAt.Format(time.RFC3339),
	}
	if t.FromPlan != nil { res.FromPlan = *t.FromPlan }
	if t.FromDurationMonths != nil { res.FromDuration = *t.FromDurationMonths }
	if t.PaymentMethod != nil { res.PaymentMethod = *t.PaymentMethod }
	if t.PaymentURL != nil { res.PaymentURL = *t.PaymentURL }
	if t.PayCode != nil { res.PayCode = *t.PayCode }
	if t.QrString != nil { res.QrString = *t.QrString }
	if t.PromoCode != nil { res.PromoCode = *t.PromoCode }
	if t.CancelReason != nil { res.CancelReason = string(*t.CancelReason) }
	if t.CancelNote != nil { res.CancelNote = *t.CancelNote }
	if t.PaidAt != nil { res.PaidAt = t.PaidAt.Format(time.RFC3339) }
	res.TokenAmount = t.TokenTopupAmount
	if t.ExpiresAt != nil { res.ExpiresAt = t.ExpiresAt.Format(time.RFC3339) }
	if t.CanceledAt != nil { res.CanceledAt = t.CanceledAt.Format(time.RFC3339) }
	var rawItems []dto_response.MyTransactionItemDetail; if err := json.Unmarshal(t.Items, &rawItems); err == nil { res.Items = rawItems }
	return res
}

func toTransactionListResponse(t entity.PaymentTransactions) dto_response.MyTransactionListResponse {
	res := dto_response.MyTransactionListResponse{
		ID: t.ID.String(), TransactionID: t.TransactionID, ChangeType: string(t.ChangeType), PrimaryStatus: t.PrimaryStatus,
		PaymentStatus: string(t.PaymentStatus), TotalAmount: t.TotalAmount, CreatedAt: t.CreatedAt.Format(time.RFC3339),
	}
	if t.PaidAt != nil { res.PaidAt = t.PaidAt.Format(time.RFC3339) }
	if t.ExpiresAt != nil { res.ExpiresAt = t.ExpiresAt.Format(time.RFC3339) }
	res.TokenAmount = t.TokenTopupAmount
	type rawItem struct { Type string; Name string; Description string }
	var items []rawItem; if err := json.Unmarshal(t.Items, &items); err == nil {
		max := 2; if len(items) < max { max = len(items) }
		for i := 0; i < max; i++ { res.Items = append(res.Items, dto_response.MyTransactionItemPreview{Type: items[i].Type, Name: items[i].Name, Description: items[i].Description}) }
	}
	return res
}
