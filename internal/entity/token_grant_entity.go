package entity

import (
	"time"

	"github.com/google/uuid"
)

// TokenGrant is a batch of membership tokens that is only valid until the
// end of the period it was bought for. Voucher and top-up tokens have no
// grant: they never expire.
type TokenGrant struct {
	ID           uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	UserID       uuid.UUID  `json:"user_id" gorm:"type:uuid;not null;index"`
	WalletID     uuid.UUID  `json:"wallet_id" gorm:"type:uuid;not null;index"`
	MembershipID uuid.UUID  `json:"membership_id" gorm:"type:uuid;not null;index"`
	CycleID      *uuid.UUID `json:"cycle_id,omitempty" gorm:"type:uuid"`
	Amount       int64      `json:"amount" gorm:"not null"`
	Remaining    int64      `json:"remaining" gorm:"not null"`
	GrantedAt    time.Time  `json:"granted_at" gorm:"not null"`
	ExpiresAt    time.Time  `json:"expires_at" gorm:"not null;index"`
	ExpiredAt    *time.Time `json:"expired_at,omitempty"`
}

func (TokenGrant) TableName() string { return "token_grants" }
