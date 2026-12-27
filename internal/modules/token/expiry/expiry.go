// Package expiry keeps membership tokens valid only for the period they were
// bought for. Usage written to the ledger (by this backend or by the AI
// service) is charged to the grant that expires first; what is left of a
// grant when its period ends is taken out of the wallet as EXPIRED.
package expiry

import (
	"context"
	"errors"
	"time"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Sync charges new usage to grants and expires the grants whose period has
// ended, for one user.
func Sync(ctx context.Context, db *gorm.DB, userID uuid.UUID, now time.Time) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return SyncTx(tx, userID, now) })
}

// SyncTx is Sync inside the caller's transaction. It locks the wallet row.
func SyncTx(tx *gorm.DB, userID uuid.UUID, now time.Time) error {
	var w entity.TokenWallet
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	var grants []entity.TokenGrant
	if err := tx.Where("user_id = ? AND expired_at IS NULL", userID).Order("expires_at, granted_at").Find(&grants).Error; err != nil {
		return err
	}

	q := tx.Where("wallet_id = ? AND direction = ? AND source_type = ? AND occurred_at <= ?", w.ID, entity.DirectionOUT, entity.SourceTypeUsage, now)
	if w.UsageSyncedAt != nil {
		q = q.Where("occurred_at > ?", *w.UsageSyncedAt)
	}
	var usage []entity.TokenLedger
	if err := q.Order("occurred_at, id").Find(&usage).Error; err != nil {
		return err
	}
	cursor := w.UsageSyncedAt
	for _, u := range usage {
		left := u.Amount
		for i := range grants {
			g := &grants[i]
			if left == 0 {
				break
			}
			if g.Remaining == 0 || g.GrantedAt.After(u.OccurredAt) || !g.ExpiresAt.After(u.OccurredAt) {
				continue
			}
			take := min(left, g.Remaining)
			g.Remaining -= take
			left -= take
		}
		at := u.OccurredAt
		cursor = &at
	}

	for i := range grants {
		g := &grants[i]
		if g.ExpiresAt.After(now) {
			continue
		}
		if amount := min(g.Remaining, w.Balance); amount > 0 {
			ledger := entity.TokenLedger{
				WalletID: w.ID, Direction: entity.DirectionOUT, Amount: amount,
				BalanceBefore: w.Balance, BalanceAfter: w.Balance - amount,
				SourceType: entity.SourceTypeExpired, ReferenceID: &g.ID,
				Description: "Token membership kedaluwarsa", OccurredAt: now, CreatedAt: now,
				Metadata: entity.TokenLedgerMetadata{},
			}
			if err := tx.Create(&ledger).Error; err != nil {
				return err
			}
			w.Balance -= amount
		}
		g.Remaining = 0
		expired := now
		g.ExpiredAt = &expired
	}

	for _, g := range grants {
		if err := tx.Model(&entity.TokenGrant{}).Where("id = ?", g.ID).
			Updates(map[string]any{"remaining": g.Remaining, "expired_at": g.ExpiredAt}).Error; err != nil {
			return err
		}
	}
	return tx.Model(&entity.TokenWallet{}).Where("id = ?", w.ID).
		Updates(map[string]any{"balance": w.Balance, "usage_synced_at": cursor, "updated_at": now}).Error
}

// Grant records tokens just added to the wallet as valid until expiresAt.
func Grant(tx *gorm.DB, userID, walletID, membershipID uuid.UUID, cycleID *uuid.UUID, amount int64, grantedAt, expiresAt time.Time) error {
	if amount <= 0 {
		return nil
	}
	return tx.Create(&entity.TokenGrant{
		UserID: userID, WalletID: walletID, MembershipID: membershipID, CycleID: cycleID,
		Amount: amount, Remaining: amount, GrantedAt: grantedAt, ExpiresAt: expiresAt,
	}).Error
}

// EndAll ends every open grant of the user now, as when a plan is switched.
func EndAll(tx *gorm.DB, userID uuid.UUID, now time.Time) error {
	if err := SyncTx(tx, userID, now); err != nil {
		return err
	}
	if err := tx.Model(&entity.TokenGrant{}).Where("user_id = ? AND expired_at IS NULL", userID).
		Update("expires_at", now).Error; err != nil {
		return err
	}
	return SyncTx(tx, userID, now)
}

// SweepDue expires the due grants of every user.
func SweepDue(ctx context.Context, db *gorm.DB, now time.Time) error {
	var users []uuid.UUID
	if err := db.WithContext(ctx).Model(&entity.TokenGrant{}).
		Where("expired_at IS NULL AND expires_at <= ?", now).Distinct().Pluck("user_id", &users).Error; err != nil {
		return err
	}
	for _, u := range users {
		if err := Sync(ctx, db, u, now); err != nil {
			return err
		}
	}
	return nil
}
