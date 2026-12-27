package repository

import (
	"context"

	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type VoucherRepository interface {
	CreateMany(ctx context.Context, tx *gorm.DB, vouchers []entity.Voucher) error
	// MarkRedeemed claims an unredeemed code for userID. ok is false when the
	// code does not exist or was already redeemed.
	MarkRedeemed(ctx context.Context, tx *gorm.DB, code string, userID uuid.UUID) (voucher entity.Voucher, ok bool, err error)
	Exists(ctx context.Context, tx *gorm.DB, code string) (bool, error)
}

type voucherRepository struct {
	db *gorm.DB
}

func NewVoucherRepository(db *gorm.DB) VoucherRepository {
	return &voucherRepository{db: db}
}

func (r *voucherRepository) conn(tx *gorm.DB) *gorm.DB {
	if tx == nil {
		return r.db
	}
	return tx
}

func (r *voucherRepository) CreateMany(ctx context.Context, tx *gorm.DB, vouchers []entity.Voucher) error {
	return r.conn(tx).WithContext(ctx).Create(&vouchers).Error
}

func (r *voucherRepository) MarkRedeemed(ctx context.Context, tx *gorm.DB, code string, userID uuid.UUID) (entity.Voucher, bool, error) {
	var rows []entity.Voucher
	err := r.conn(tx).WithContext(ctx).Raw(
		`UPDATE vouchers SET redeemed_by = ?, redeemed_at = now()
		 WHERE code = ? AND redeemed_by IS NULL
		 RETURNING *`, userID, code,
	).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return entity.Voucher{}, false, err
	}
	return rows[0], true, nil
}

func (r *voucherRepository) Exists(ctx context.Context, tx *gorm.DB, code string) (bool, error) {
	var n int64
	err := r.conn(tx).WithContext(ctx).Model(&entity.Voucher{}).Where("code = ?", code).Count(&n).Error
	return n > 0, err
}
