package service

import (
	"context"
	"errors"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrCreditCoversPrice: the unused value of the current plan is worth as much
// as the plan being bought, so the switch cannot be charged.
var ErrCreditCoversPrice = errors.New("sisa nilai paketmu sudah melebihi harga paket ini, pilih durasi yang lebih panjang atau tunggu paketmu berakhir")

// ChangeQuote is what buying a duration means for the user's current plan.
type ChangeQuote struct {
	ChangeType    entity.ChangeType
	Credit        int64
	RemainingDays int
}

func isPaidPlan(name entity.PlanName) bool {
	return name != entity.PlanNameStandard && name != entity.PlanNameStarter
}

// QuoteChange decides on the server whether buying target is a new purchase,
// a renewal, an upgrade or a downgrade, and for a switch the credit: the
// unused share of every period still open, each at the price it was bought.
func QuoteChange(ctx context.Context, db *gorm.DB, userID uuid.UUID, target entity.PlanDuration, now time.Time) (ChangeQuote, error) {
	db = db.WithContext(ctx)
	var targetPlan entity.MembershipPlans
	if err := db.Where("id = ?", target.PlanID).First(&targetPlan).Error; err != nil {
		return ChangeQuote{}, err
	}
	var m entity.Memberships
	err := db.Where("user_id = ?", userID).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ChangeQuote{ChangeType: entity.ChangeTypeNewPurchase}, nil
	}
	if err != nil {
		return ChangeQuote{}, err
	}
	// In the grace week only the ended plan can be renewed; nothing is left
	// to credit.
	if m.IsActive && m.InGrace(now) && m.PlanName == targetPlan.PlanName {
		return ChangeQuote{ChangeType: entity.ChangeTypeRenewal}, nil
	}
	if !m.IsActive || !isPaidPlan(m.PlanName) || m.ExpiredAt == nil || !m.ExpiredAt.After(now) {
		return ChangeQuote{ChangeType: entity.ChangeTypeNewPurchase}, nil
	}
	q := ChangeQuote{RemainingDays: int(m.ExpiredAt.Sub(now).Hours() / 24)}
	switch {
	case m.PlanName == targetPlan.PlanName:
		q.ChangeType = entity.ChangeTypeRenewal
		return q, nil
	case tierRank[targetPlan.PlanName] > tierRank[m.PlanName]:
		q.ChangeType = entity.ChangeTypeUpgrade
	default:
		q.ChangeType = entity.ChangeTypeDowngrade
	}
	var cycles []entity.SubscriptionCycle
	if err := db.Where("membership_id = ? AND status = ?", m.ID, entity.CycleStatusActive).Find(&cycles).Error; err != nil {
		return ChangeQuote{}, err
	}
	for _, c := range cycles {
		q.Credit += c.Credit(now)
	}
	if q.Credit >= target.FinalPrice {
		return q, ErrCreditCoversPrice
	}
	return q, nil
}
