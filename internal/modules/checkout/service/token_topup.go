package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"
	"rextra-backend/internal/utils"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// Token REXTRA top-up (RFS Rextra Club G.2, user's decisions 2026-12-28):
// a custom amount of 1–5.000 tokens priced by the tier of the whole
// transaction, or one of at most six bundles. The admin fee is added like
// for a plan, and the tokens do not expire.
const (
	TopupMinTokens  int64 = 1
	TopupMaxTokens  int64 = 5000
	maxTopupBundles       = 6
)

// tokenTiers: price per token by how many tokens one transaction buys.
var tokenTiers = []dto_response.TokenPriceTier{
	{FromTokens: 1, ToTokens: 9, PricePerToken: 1000},
	{FromTokens: 10, ToTokens: 24, PricePerToken: 950},
	{FromTokens: 25, ToTokens: 100, PricePerToken: 900},
	{FromTokens: 101, ToTokens: 250, PricePerToken: 850},
	{FromTokens: 251, ToTokens: 1000, PricePerToken: 800},
	{FromTokens: 1001, ToTokens: 0, PricePerToken: 750},
}

// TokenPrice is what n tokens cost in one transaction, before the admin fee.
func TokenPrice(n int64) int64 {
	for _, t := range tokenTiers {
		if n >= t.FromTokens && (t.ToTokens == 0 || n <= t.ToTokens) {
			return n * t.PricePerToken
		}
	}
	return 0
}

func (s *checkoutService) activeBundles(ctx context.Context) ([]entity.TokenBundlePackage, error) {
	var bundles []entity.TokenBundlePackage
	err := s.db.WithContext(ctx).Where("is_active = ?", true).
		Order("display_order, token_amount").Limit(maxTopupBundles).Find(&bundles).Error
	return bundles, err
}

func (s *checkoutService) TopupOptions(ctx context.Context) (dto_response.TokenTopupOptionsResponse, error) {
	bundles, err := s.activeBundles(ctx)
	if err != nil {
		return dto_response.TokenTopupOptionsResponse{}, myerror.DatabaseError(err)
	}
	res := dto_response.TokenTopupOptionsResponse{
		Bundles: make([]dto_response.TokenTopupBundle, 0, len(bundles)), Tiers: tokenTiers,
		MinTokens: TopupMinTokens, MaxTokens: TopupMaxTokens, AdminFee: AdminFee,
	}
	for _, b := range bundles {
		res.Bundles = append(res.Bundles, dto_response.TokenTopupBundle{ID: b.ID.String(), Name: b.Name, TokenAmount: b.TokenAmount, PriceRp: b.PriceRp, Label: b.Label})
	}
	return res, nil
}

func (s *checkoutService) InitiateTopup(ctx context.Context, userID uuid.UUID, req dto_request.TokenTopupRequest) (dto_response.CheckoutInitiateResponse, error) {
	none := dto_response.CheckoutInitiateResponse{}
	existingPending, err := s.repo.GetPendingTransactionByUserID(ctx, nil, userID)
	if err == nil {
		return none, &ErrPendingTransactionExists{TransactionID: existingPending.TransactionID}
	}

	bundleID, tokens, price, err := s.topupWhat(ctx, req.BundleID, req.TokenAmount)
	if err != nil {
		return none, err
	}
	promo, promoCode, err := promoForPayment(s.db.WithContext(ctx), userID, req.PromoCode, promoPurchase{TokenPrice: price})
	if err != nil {
		return none, err
	}

	amount := price - promo.Amount + AdminFee
	channel, mobileNumber, err := s.paymentChannel(req.PaymentMethod, req.PhoneNumber, amount)
	if err != nil {
		return none, err
	}

	user, err := s.userRepo.GetByID(ctx, nil, userID)
	if err != nil {
		return none, myerror.DatabaseError(err)
	}
	var membershipID *uuid.UUID
	if m, err := s.repo.GetMembershipByUserID(ctx, nil, userID); err == nil {
		membershipID = &m.ID
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return none, myerror.DatabaseError(err)
	}

	transactionID := utils.GenerateTransactionID()
	expiresAt := paymentExpiry()
	trx := entity.NewPaymentTransaction(
		transactionID, userID, membershipID, entity.ChangeTypeTokenTopup, nil, "Token", nil, 0,
		nil, nil, bundleID, tokens, price, price, promo.Amount, 0, AdminFee, amount,
		promoCode, req.PaymentMethod, transactionID, user.Fullname, user.Email, topupItems(bundleID, tokens, price), &expiresAt,
	)
	trx.TokenDiscountAmount = promo.Amount
	_, res, err := s.startPayment(ctx, trx, channel, mobileNumber, fmt.Sprintf("REXTRA Token %d token", tokens))
	return res, err
}

// topupWhat resolves a bundle or a custom amount to tokens and price.
func (s *checkoutService) topupWhat(ctx context.Context, bundleID *string, tokenAmount int64) (*uuid.UUID, int64, int64, error) {
	hasBundle := bundleID != nil && *bundleID != ""
	switch {
	case hasBundle && tokenAmount != 0:
		return nil, 0, 0, myerror.New("pilih paket token atau isi jumlah token, bukan keduanya", myerror.Error_InvalidRequest)
	case hasBundle:
		b, err := s.activeBundle(ctx, *bundleID)
		if err != nil {
			return nil, 0, 0, err
		}
		return &b.ID, b.TokenAmount, b.PriceRp, nil
	default:
		if tokenAmount < TopupMinTokens || tokenAmount > TopupMaxTokens {
			return nil, 0, 0, myerror.New(fmt.Sprintf("jumlah token harus %d sampai %d", TopupMinTokens, TopupMaxTokens), myerror.Error_InvalidRequest)
		}
		return nil, tokenAmount, TokenPrice(tokenAmount), nil
	}
}

// CalculateTopup prices a token purchase with its promo before paying. A
// code that does not apply is reported, not refused.
func (s *checkoutService) CalculateTopup(ctx context.Context, userID uuid.UUID, req dto_request.TokenTopupCalculateRequest) (dto_response.TokenTopupCalculateResponse, error) {
	_, tokens, price, err := s.topupWhat(ctx, req.BundleID, req.TokenAmount)
	if err != nil {
		return dto_response.TokenTopupCalculateResponse{}, err
	}
	res := dto_response.TokenTopupCalculateResponse{TokenAmount: tokens, TokenPrice: price, AdminFee: AdminFee}
	if req.PromoCode != nil && strings.TrimSpace(*req.PromoCode) != "" {
		q, msg, err := applyPromo(s.db.WithContext(ctx), userID, *req.PromoCode, promoPurchase{TokenPrice: price})
		if err != nil {
			return res, myerror.DatabaseError(err)
		}
		if msg != "" {
			res.PromoErrMsg = msg
		} else {
			res.DiscountAmount, res.PromoApplied, res.PromoCode = q.Amount, true, q.Promo.Code
		}
	}
	res.TotalAmount = price - res.DiscountAmount + AdminFee
	return res, nil
}

func topupItems(bundleID *uuid.UUID, tokens, price int64) datatypes.JSON {
	item := map[string]any{"type": "token_topup", "name": "Top up REXTRA Token", "description": fmt.Sprintf("%d token", tokens),
		"price": price, "quantity": 1, "subtotal": price, "token_amount": tokens}
	if bundleID != nil {
		item["bundle_package_id"] = bundleID.String()
	}
	b, _ := json.Marshal([]map[string]any{item})
	return datatypes.JSON(b)
}
