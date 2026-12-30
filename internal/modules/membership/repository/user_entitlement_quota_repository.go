package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"rextra-backend/internal/entity"
)

type UserEntitlementQuotaRepository interface {
	Create(ctx context.Context, tx *gorm.DB, quota entity.UserEntitlementQuota) error
	InvalidateByMembershipID(ctx context.Context, tx *gorm.DB, membershipID uuid.UUID) error
}

type userEntitlementQuotaRepository struct {
	db *gorm.DB
}

func NewUserEntitlementQuotaRepository(db *gorm.DB) UserEntitlementQuotaRepository {
	return &userEntitlementQuotaRepository{db: db}
}

func (r *userEntitlementQuotaRepository) Create(ctx context.Context, tx *gorm.DB, quota entity.UserEntitlementQuota) error {
	if tx == nil { tx = r.db }
	// A renewal starts a new cycle on the row of the last one.
	return tx.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "membership_id"}, {Name: "entitlement_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"entitlement_key", "quota_granted", "quota_used", "quota_remaining",
			"cycle_started_at", "cycle_expired_at", "updated_at"}),
	}).Create(&quota).Error
}

func (r *userEntitlementQuotaRepository) InvalidateByMembershipID(ctx context.Context, tx *gorm.DB, membershipID uuid.UUID) error {
	if tx == nil { tx = r.db }
	now := time.Now().UTC()
	return tx.WithContext(ctx).
		Model(&entity.UserEntitlementQuota{}).
		Where("membership_id = ? AND (cycle_expired_at IS NULL OR cycle_expired_at > ?)", membershipID, now).
		Update("cycle_expired_at", now).Error
}
