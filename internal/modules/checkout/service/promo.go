package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	dto_request "rextra-backend/internal/dto/request"
	dto_response "rextra-backend/internal/dto/response"
	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Kode promo (user's decisions, 2026-12-28):
//   - a promo cuts the part of the purchase its applies_to names: MEMBERSHIP
//     the plan, TOKEN_TOPUP the tokens, GLOBAL both;
//   - its quota (total and per user) is used only by a paid transaction, so
//     current_redemptions and discount_redemptions are written when the
//     payment settles; here they are only checked;
//   - the app lists the public promos that fit the purchase.

const msgPromoInvalid = "Kode promo tidak valid. Periksa kembali dan coba lagi."

// promoPurchase is what a promo is checked against.
type promoPurchase struct {
	PlanName        string // empty without a plan
	MembershipPrice int64
	TokenPrice      int64
}

// promoQuote is what an applicable promo cuts, and how much of it comes
// off the tokens.
type promoQuote struct {
	Promo     entity.Discounts
	Amount    int64
	TokenPart int64
}

func normalizePromoCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func findPromo(db *gorm.DB, code string) (entity.Discounts, bool, error) {
	var d entity.Discounts
	err := db.Where("UPPER(code) = ?", normalizePromoCode(code)).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return d, false, nil
	}
	return d, err == nil, err
}

func planTargets(d entity.Discounts) []string {
	var targets []string
	if len(d.MembershipPlanTargets) > 0 {
		_ = json.Unmarshal(d.MembershipPlanTargets, &targets)
	}
	return targets
}

func rupiah(n int64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return "Rp" + b.String()
}

// checkPromo says what the promo cuts from the purchase, or why it does
// not apply.
func checkPromo(db *gorm.DB, userID uuid.UUID, d entity.Discounts, p promoPurchase, now time.Time) (promoQuote, string, error) {
	if d.Status != entity.DiscountStatusActive || (d.StartsAt != nil && now.Before(*d.StartsAt)) {
		return promoQuote{}, msgPromoInvalid, nil
	}
	if d.EndsAt != nil && now.After(*d.EndsAt) {
		return promoQuote{}, "Kode promo ini sudah berakhir.", nil
	}
	if d.MaxTotalRedemptions != nil && d.CurrentRedemptions >= *d.MaxTotalRedemptions {
		return promoQuote{}, "Kuota kode promo ini sudah habis.", nil
	}
	if d.MaxRedemptionsPerUser != nil {
		var used int64
		if err := db.Model(&entity.DiscountRedemption{}).
			Where("discount_id = ? AND user_id = ? AND status = ?", d.ID, userID, entity.RedemptionStatusApplied).
			Count(&used).Error; err != nil {
			return promoQuote{}, "", err
		}
		if used >= int64(*d.MaxRedemptionsPerUser) {
			return promoQuote{}, "Kamu sudah memakai kode promo ini.", nil
		}
	}

	plan, tokens := p.MembershipPrice, p.TokenPrice
	switch d.AppliesTo {
	case entity.DiscountAppliesToMembership:
		if plan == 0 {
			return promoQuote{}, "Kode ini tidak berlaku untuk top up token.", nil
		}
		tokens = 0
	case entity.DiscountAppliesToTokenTopup:
		if tokens == 0 {
			return promoQuote{}, "Kode ini hanya berlaku untuk top up token.", nil
		}
		plan = 0
	case entity.DiscountAppliesToGlobal:
	default:
		return promoQuote{}, msgPromoInvalid, nil
	}
	if targets := planTargets(d); plan > 0 && len(targets) > 0 {
		matched := false
		for _, t := range targets {
			matched = matched || strings.EqualFold(t, p.PlanName)
		}
		if !matched {
			return promoQuote{}, fmt.Sprintf("Kode ini hanya berlaku untuk %s Plan.", strings.Join(targets, "/")), nil
		}
	}
	base := plan + tokens
	if d.MinPurchaseAmount != nil && base < *d.MinPurchaseAmount {
		return promoQuote{}, fmt.Sprintf("Minimal pembelian %s.", rupiah(*d.MinPurchaseAmount)), nil
	}
	amount := d.CalculateDiscount(base)
	tokenPart := int64(0)
	if base > 0 {
		tokenPart = amount * tokens / base
	}
	return promoQuote{Promo: d, Amount: amount, TokenPart: tokenPart}, "", nil
}

// applyPromo checks a typed code against the purchase. The message is for
// the user; err is a failure of the server.
func applyPromo(db *gorm.DB, userID uuid.UUID, code string, p promoPurchase) (promoQuote, string, error) {
	d, found, err := findPromo(db, code)
	if err != nil {
		return promoQuote{}, "", err
	}
	if !found {
		return promoQuote{}, msgPromoInvalid, nil
	}
	return checkPromo(db, userID, d, p, time.Now().UTC())
}

// promoForPayment is applyPromo for a transaction about to be created: a
// code that does not apply stops it.
func promoForPayment(db *gorm.DB, userID uuid.UUID, code *string, p promoPurchase) (promoQuote, *string, error) {
	if code == nil || strings.TrimSpace(*code) == "" {
		return promoQuote{}, nil, nil
	}
	q, msg, err := applyPromo(db, userID, *code, p)
	if err != nil {
		return promoQuote{}, nil, myerror.DatabaseError(err)
	}
	if msg != "" {
		return promoQuote{}, nil, myerror.New(msg, myerror.Error_InvalidRequest)
	}
	applied := q.Promo.Code
	return q, &applied, nil
}

// purchaseOf prices what the promo list or a quote is for.
func (s *checkoutService) purchaseOf(ctx context.Context, durationID, bundleID string, tokenAmount int64) (promoPurchase, error) {
	var p promoPurchase
	if durationID != "" {
		id, err := uuid.Parse(durationID)
		if err != nil {
			return p, myerror.InvalidRequest(err)
		}
		d, err := s.repo.GetPlanDurationByID(ctx, nil, id)
		if err != nil {
			return p, myerror.RecordNotFound("plan duration")
		}
		p.PlanName, p.MembershipPrice = string(d.Plan.PlanName), d.FinalPrice
	}
	switch {
	case bundleID != "":
		b, err := s.activeBundle(ctx, bundleID)
		if err != nil {
			return p, err
		}
		p.TokenPrice = b.PriceRp
	case tokenAmount > 0:
		p.TokenPrice = TokenPrice(tokenAmount)
	}
	return p, nil
}

// activeBundle finds a bundle that is still on sale.
func (s *checkoutService) activeBundle(ctx context.Context, bundleID string) (entity.TokenBundlePackage, error) {
	id, err := uuid.Parse(bundleID)
	if err != nil {
		return entity.TokenBundlePackage{}, myerror.RecordNotFound("paket token")
	}
	bundles, err := s.activeBundles(ctx)
	if err != nil {
		return entity.TokenBundlePackage{}, myerror.DatabaseError(err)
	}
	for _, b := range bundles {
		if b.ID == id {
			return b, nil
		}
	}
	return entity.TokenBundlePackage{}, myerror.RecordNotFound("paket token")
}

// publicPromos are the public promos still running with quota left.
func (s *checkoutService) publicPromos(ctx context.Context, now time.Time) ([]entity.Discounts, error) {
	var ds []entity.Discounts
	err := s.db.WithContext(ctx).
		Where("status = ? AND is_public = true", entity.DiscountStatusActive).
		Where("starts_at IS NULL OR starts_at <= ?", now).
		Where("ends_at IS NULL OR ends_at >= ?", now).
		Where("max_total_redemptions IS NULL OR current_redemptions < max_total_redemptions").
		Order("priority DESC, ends_at NULLS LAST, created_at DESC").
		Find(&ds).Error
	return ds, err
}

func (s *checkoutService) promoInfos(ctx context.Context, userID uuid.UUID, p promoPurchase) ([]dto_response.PromoInfo, error) {
	now := time.Now().UTC()
	ds, err := s.publicPromos(ctx, now)
	if err != nil {
		return nil, myerror.DatabaseError(err)
	}
	out := make([]dto_response.PromoInfo, 0, len(ds))
	for _, d := range ds {
		q, reason, err := checkPromo(s.db.WithContext(ctx), userID, d, p, now)
		if err != nil {
			return nil, myerror.DatabaseError(err)
		}
		info := dto_response.PromoInfo{
			Code: d.Code, Name: d.Name, Description: d.Description, AppliesTo: string(d.AppliesTo),
			DiscountType: string(d.DiscountType), Value: d.Value, MaxDiscountAmount: d.MaxDiscountAmount,
			MinPurchaseAmount: d.MinPurchaseAmount, PlanTargets: planTargets(d),
			Eligible: reason == "", Reason: reason, DiscountAmount: q.Amount,
		}
		if d.EndsAt != nil {
			e := d.EndsAt.UTC().Format(time.RFC3339)
			info.EndsAt = &e
		}
		if d.MaxTotalRedemptions != nil {
			left := *d.MaxTotalRedemptions - d.CurrentRedemptions
			info.Remaining = &left
		}
		out = append(out, info)
	}
	return out, nil
}

// ListPromos is the Promo REXTRA page: public promos, each marked usable
// or not for this purchase.
func (s *checkoutService) ListPromos(ctx context.Context, userID uuid.UUID, req dto_request.PromoListRequest) ([]dto_response.PromoInfo, error) {
	p, err := s.purchaseOf(ctx, req.DurationID, req.BundleID, req.TokenAmount)
	if err != nil {
		return nil, err
	}
	return s.promoInfos(ctx, userID, p)
}
