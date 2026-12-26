package service

import (
	"context"
	"errors"
	"fmt"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/voucher/repository"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	DefaultVoucherTokenAmount = 3
	maxVouchersPerBatch       = 500
	maxVoucherTokenAmount     = 1000
)

type VoucherService interface {
	Generate(ctx context.Context, adminID string, count int, tokenAmount int64, prefix string) ([]string, error)
	Redeem(ctx context.Context, userID, code string) (tokensAdded int64, balance int64, err error)
}

type voucherService struct {
	repo repository.VoucherRepository
	db   *gorm.DB
}

func NewVoucherService(repo repository.VoucherRepository, db *gorm.DB) VoucherService {
	return &voucherService{repo: repo, db: db}
}

func badRequest(msg string) error {
	return myerror.New(msg, myerror.Error_InvalidRequest)
}

func (s *voucherService) Generate(ctx context.Context, adminID string, count int, tokenAmount int64, prefix string) ([]string, error) {
	admin, err := uuid.Parse(adminID)
	if err != nil {
		return nil, myerror.UserNotLogin()
	}
	if count < 1 || count > maxVouchersPerBatch {
		return nil, badRequest(fmt.Sprintf("Jumlah kode harus 1-%d", maxVouchersPerBatch))
	}
	if tokenAmount == 0 {
		tokenAmount = DefaultVoucherTokenAmount
	}
	if tokenAmount < 1 || tokenAmount > maxVoucherTokenAmount {
		return nil, badRequest(fmt.Sprintf("Jumlah token per kode harus 1-%d", maxVoucherTokenAmount))
	}
	if prefix == "" {
		prefix = DefaultVoucherPrefix
	}

	seen := make(map[string]bool, count)
	vouchers := make([]entity.Voucher, 0, count)
	codes := make([]string, 0, count)
	for len(codes) < count {
		code, err := NewVoucherCode(prefix)
		if err != nil {
			return nil, badRequest(err.Error())
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
		vouchers = append(vouchers, entity.Voucher{ID: uuid.New(), Code: code, TokenAmount: tokenAmount, CreatedBy: admin})
	}
	// A clash with an existing code (31^12 space) fails the whole batch; the admin retries.
	if err := s.repo.CreateMany(ctx, nil, vouchers); err != nil {
		return nil, myerror.DatabaseError(err)
	}
	return codes, nil
}

func (s *voucherService) Redeem(ctx context.Context, userID, code string) (int64, int64, error) {
	user, err := uuid.Parse(userID)
	if err != nil {
		return 0, 0, myerror.UserNotLogin()
	}
	code = NormalizeVoucherCode(code)
	if code == "" {
		return 0, 0, badRequest("Kode akses wajib diisi")
	}

	var added, balance int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		voucher, ok, err := s.repo.MarkRedeemed(ctx, tx, code, user)
		if err != nil {
			return myerror.DatabaseError(err)
		}
		if !ok {
			exists, err := s.repo.Exists(ctx, tx, code)
			if err != nil {
				return myerror.DatabaseError(err)
			}
			if !exists {
				return myerror.RecordNotFound("kode akses")
			}
			return myerror.New("Kode akses sudah dipakai", myerror.Error_RecordAlreadyExist)
		}

		wallet, err := lockWallet(tx, user)
		if err != nil {
			return myerror.DatabaseError(err)
		}
		before := wallet.Balance
		wallet.Balance += voucher.TokenAmount
		if err := tx.Model(&wallet).Updates(map[string]any{"balance": wallet.Balance, "updated_at": gorm.Expr("now()")}).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		ref := voucher.ID
		entry := entity.TokenLedger{
			WalletID:      wallet.ID,
			Direction:     entity.DirectionIN,
			Amount:        voucher.TokenAmount,
			BalanceBefore: before,
			BalanceAfter:  wallet.Balance,
			SourceType:    entity.SourceTypeTopup,
			ReferenceID:   &ref,
			Description:   "Kode akses " + code,
			Metadata:      entity.TokenLedgerMetadata{"voucher_code": code},
		}
		if err := tx.Omit(clause.Associations).Create(&entry).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		added, balance = voucher.TokenAmount, wallet.Balance
		return nil
	})
	if err != nil {
		var my myerror.Error
		if errors.As(err, &my) {
			return 0, 0, my
		}
		return 0, 0, myerror.DatabaseError(err)
	}
	return added, balance, nil
}

// lockWallet returns the user's wallet row locked for update, creating it first if missing.
func lockWallet(tx *gorm.DB, userID uuid.UUID) (entity.TokenWallet, error) {
	if err := tx.Exec(
		`INSERT INTO token_wallet (user_id, balance, updated_at) VALUES (?, 0, now())
		 ON CONFLICT (user_id) DO NOTHING`, userID,
	).Error; err != nil {
		return entity.TokenWallet{}, err
	}
	var wallet entity.TokenWallet
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", userID).First(&wallet).Error
	return wallet, err
}
