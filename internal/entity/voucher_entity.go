package entity

import (
	"time"

	"github.com/google/uuid"
)

// Voucher is an access code an admin hands out; redeeming it once tops up
// the redeemer's token wallet by TokenAmount.
type Voucher struct {
	ID          uuid.UUID  `json:"id" gorm:"type:uuid;primaryKey;default:uuid_generate_v4()"`
	Code        string     `json:"code" gorm:"type:varchar(40);not null;uniqueIndex"`
	TokenAmount int64      `json:"token_amount" gorm:"not null"`
	CreatedBy   uuid.UUID  `json:"created_by" gorm:"type:uuid;not null"`
	RedeemedBy  *uuid.UUID `json:"redeemed_by" gorm:"type:uuid"`
	RedeemedAt  *time.Time `json:"redeemed_at" gorm:"type:timestamptz"`
	CreatedAt   time.Time  `json:"created_at" gorm:"not null;default:CURRENT_TIMESTAMP"`
}

func (Voucher) TableName() string {
	return "vouchers"
}
