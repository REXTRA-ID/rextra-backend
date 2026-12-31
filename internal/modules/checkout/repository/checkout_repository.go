package repository

import (
	"time"
	"context"
	"strings"
	"rextra-backend/internal/entity"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type (
	CheckoutRepository interface {
		CreateTransaction(ctx context.Context, tx *gorm.DB, model entity.PaymentTransactions) (entity.PaymentTransactions, error)
		GetTransactionByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.PaymentTransactions, error)
		GetTransactionByTransactionID(ctx context.Context, tx *gorm.DB, transactionID string) (entity.PaymentTransactions, error)
		GetTransactionsByUserID(ctx context.Context, tx *gorm.DB, userID uuid.UUID, filter GetTransactionsFilter) ([]entity.PaymentTransactions, int64, error)
		GetPendingTransactionByUserID(ctx context.Context, tx *gorm.DB, userID uuid.UUID) (entity.PaymentTransactions, error)
		UpdateTransaction(ctx context.Context, tx *gorm.DB, model entity.PaymentTransactions) (entity.PaymentTransactions, error)
		GetMembershipByUserID(ctx context.Context, tx *gorm.DB, userID uuid.UUID) (entity.Memberships, error)
		GetPlanDurationByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.PlanDuration, error)
		GetTokenBundleByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.TokenBundlePackage, error)
		GetActiveTokenBundles(ctx context.Context, tx *gorm.DB) ([]entity.TokenBundlePackage, error)
	}

	GetTransactionsFilter struct {
		Page     int
		PageSize int
		Status   string
		Category string
		Search   string
		State    string
		From, To time.Time // zero: any date
	}

	checkoutRepository struct {
		db *gorm.DB
	}
)

func NewCheckoutRepository(db *gorm.DB) CheckoutRepository {
	return &checkoutRepository{db: db}
}

func (r *checkoutRepository) CreateTransaction(ctx context.Context, tx *gorm.DB, model entity.PaymentTransactions) (entity.PaymentTransactions, error) {
	if tx == nil { tx = r.db }
	if err := tx.WithContext(ctx).Create(&model).Error; err != nil { return entity.PaymentTransactions{}, err }
	return model, nil
}

func (r *checkoutRepository) GetTransactionByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.PaymentTransactions, error) {
	if tx == nil { tx = r.db }
	var model entity.PaymentTransactions
	if err := tx.WithContext(ctx).Preload("Plan").Preload("Duration").Preload("TokenBundlePackage").First(&model, "id = ?", id).Error; err != nil { return entity.PaymentTransactions{}, err }
	return model, nil
}

func (r *checkoutRepository) GetTransactionByTransactionID(ctx context.Context, tx *gorm.DB, transactionID string) (entity.PaymentTransactions, error) {
	if tx == nil { tx = r.db }
	var model entity.PaymentTransactions
	if err := tx.WithContext(ctx).Preload("Plan").Preload("Duration").Preload("TokenBundlePackage").First(&model, "transaction_id = ?", transactionID).Error; err != nil { return entity.PaymentTransactions{}, err }
	return model, nil
}

// likeEscaper makes %, _ and \ in a search plain text for ILIKE.
var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

func (r *checkoutRepository) GetTransactionsByUserID(ctx context.Context, tx *gorm.DB, userID uuid.UUID, filter GetTransactionsFilter) ([]entity.PaymentTransactions, int64, error) {
	if tx == nil { tx = r.db }
	query := tx.WithContext(ctx).Model(&entity.PaymentTransactions{}).Where("user_id = ?", userID)
	if filter.Status != "" { query = query.Where("payment_status = ?", filter.Status) }
	switch filter.Category {
	case "club": query = query.Where("change_type <> ?", entity.ChangeTypeTokenTopup)
	case "token": query = query.Where("(change_type = ? OR token_topup_amount > 0)", entity.ChangeTypeTokenTopup)
	}
	// The date the app shows: when it was paid, else when it was made.
	if !filter.From.IsZero() { query = query.Where("COALESCE(paid_at, created_at) >= ? AND COALESCE(paid_at, created_at) < ?", filter.From, filter.To) }
	now := time.Now().UTC()
	switch filter.State {
	case "success": query = query.Where("payment_status = ?", entity.PaymentStatusPaid)
	case "pending": query = query.Where("payment_status = ? AND (expires_at IS NULL OR expires_at > ?)", entity.PaymentStatusPending, now)
	case "failed": query = query.Where("(payment_status IN ? OR (payment_status = ? AND expires_at <= ?))",
		[]entity.PaymentStatus{entity.PaymentStatusFailed, entity.PaymentStatusExpired}, entity.PaymentStatusPending, now)
	case "cancelled": query = query.Where("payment_status = ?", entity.PaymentStatusCanceled)
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		like := "%" + likeEscaper.Replace(q) + "%"
		query = query.Where(`(transaction_id ILIKE ? OR EXISTS (SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(items) = 'array' THEN items ELSE '[]'::jsonb END) AS item WHERE item->>'name' ILIKE ?))`, like, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil { return nil, 0, err }
	offset := filter.Page * filter.PageSize
	if filter.PageSize == 0 { filter.PageSize = 20 }
	var models []entity.PaymentTransactions
	if err := query.Order("created_at DESC").Offset(offset).Limit(filter.PageSize).Find(&models).Error; err != nil { return nil, 0, err }
	return models, total, nil
}

func (r *checkoutRepository) GetPendingTransactionByUserID(ctx context.Context, tx *gorm.DB, userID uuid.UUID) (entity.PaymentTransactions, error) {
	if tx == nil { tx = r.db }
	var model entity.PaymentTransactions
	if err := tx.WithContext(ctx).Where("user_id = ? AND payment_status = ?", userID, entity.PaymentStatusPending).
		// An invoice past its expiry can no longer be paid, so it must not
		// block a new checkout even before the gateway reports it expired.
		Where("expires_at IS NULL OR expires_at > ?", time.Now().UTC()).
		Order("created_at DESC").First(&model).Error; err != nil { return entity.PaymentTransactions{}, err }
	return model, nil
}

func (r *checkoutRepository) UpdateTransaction(ctx context.Context, tx *gorm.DB, model entity.PaymentTransactions) (entity.PaymentTransactions, error) {
	if tx == nil { tx = r.db }
	if err := tx.WithContext(ctx).Save(&model).Error; err != nil { return entity.PaymentTransactions{}, err }
	return model, nil
}

func (r *checkoutRepository) GetMembershipByUserID(ctx context.Context, tx *gorm.DB, userID uuid.UUID) (entity.Memberships, error) {
	if tx == nil { tx = r.db }
	var model entity.Memberships
	if err := tx.WithContext(ctx).Preload("Duration").First(&model, "user_id = ?", userID).Error; err != nil { return entity.Memberships{}, err }
	return model, nil
}

func (r *checkoutRepository) GetPlanDurationByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.PlanDuration, error) {
	if tx == nil { tx = r.db }
	var model entity.PlanDuration
	if err := tx.WithContext(ctx).Preload("Plan").First(&model, "id = ?", id).Error; err != nil { return entity.PlanDuration{}, err }
	return model, nil
}

func (r *checkoutRepository) GetTokenBundleByID(ctx context.Context, tx *gorm.DB, id uuid.UUID) (entity.TokenBundlePackage, error) {
	if tx == nil { tx = r.db }
	var model entity.TokenBundlePackage
	if err := tx.WithContext(ctx).First(&model, "id = ? AND is_active = true", id).Error; err != nil { return entity.TokenBundlePackage{}, err }
	return model, nil
}

func (r *checkoutRepository) GetActiveTokenBundles(ctx context.Context, tx *gorm.DB) ([]entity.TokenBundlePackage, error) {
	if tx == nil { tx = r.db }
	var models []entity.TokenBundlePackage
	if err := tx.WithContext(ctx).Where("is_active = true").Order("display_order ASC").Find(&models).Error; err != nil { return nil, err }
	return models, nil
}
