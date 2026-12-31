// Package account deletes a user's account and everything kept about them,
// as Google Play, the App Store and the privacy policy require.
package account

import (
	"context"
	"log"
	"time"

	"rextra-backend/internal/entity"
	myerror "rextra-backend/internal/pkg/error"

	"firebase.google.com/go/v4/auth"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Confirmation is the word the user types; it keeps a stray request from
// deleting an account.
const Confirmation = "HAPUS"

const (
	firebaseTimeout = 10 * time.Second
	syncTimeout     = 8 * time.Second
)

// settler asks the payment service whether a bill was paid, and activates
// what was bought.
type settler interface {
	SyncWithGateway(ctx context.Context, transactionID string) error
}

// identities is the part of the Firebase auth client that holds sign-ins.
type identities interface {
	GetUserByEmail(ctx context.Context, email string) (*auth.UserRecord, error)
	DeleteUser(ctx context.Context, uid string) error
}

type Service struct {
	db       *gorm.DB
	firebase identities // nil when Firebase is off
	payments settler    // nil in tests
}

// statements remove or anonymise every row about user @id. Tables whose
// foreign key cascades from users go with the account and are not listed.
// TestEveryUserColumnIsHandled fails when a new table is missing here.
// GORM does not fill in @id when a cast follows it as @id::uuid.
var statements = []string{
	// These block the cascade from kenalidiri_feedback.
	`DELETE FROM careerprofile_feedback_obstacles WHERE feedback_id IN (
		SELECT id FROM kenalidiri_feedback WHERE respondent_user_id = CAST(@id AS uuid))`,
	`DELETE FROM careerprofile_feedback_expert_obstacles WHERE feedback_id IN (
		SELECT id FROM kenalidiri_feedback WHERE respondent_user_id = CAST(@id AS uuid))`,

	// Bookkeeping needs the purchase, not who made it, and Purge removes it
	// after ten years. The payment service keeps its own record under
	// payment_external_id.
	`UPDATE payment_transactions SET membership_id = NULL, user_name = '', user_email = '', payment_callback_data = NULL,
		payment_url = NULL, pay_code = NULL, qr_string = NULL, cancel_note = NULL,
		purge_after = now() + interval '10 years' WHERE user_id = CAST(@id AS uuid)`,
	`UPDATE discount_redemptions SET user_name = NULL WHERE user_id = CAST(@id AS uuid)`,
	// Used codes stay used.
	`UPDATE vouchers SET redeemed_by = NULL WHERE redeemed_by = CAST(@id AS uuid)`,
	`UPDATE redemption_codes SET redeemed_by = NULL WHERE redeemed_by = @id`,
	// The purchase stays, but its Firestore copy goes with the account.
	`INSERT INTO realtime_outbox (topic, entity_id, user_id)
		SELECT 'payment', transaction_id, user_id FROM payment_transactions WHERE user_id = CAST(@id AS uuid)
		ON CONFLICT (topic, entity_id) DO UPDATE SET version = nextval('realtime_outbox_version')`,

	`DELETE FROM topup_transaction WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM token_ledger WHERE wallet_id IN (SELECT id FROM token_wallet WHERE user_id = CAST(@id AS uuid))`,
	`DELETE FROM token_wallet WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM token_transactions WHERE user_id = @id`,
	`DELETE FROM token_usage_histories WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM token_grants WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM poin_transactions WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM user_entitlement_quotas WHERE membership_id IN (SELECT id FROM memberships WHERE user_id = CAST(@id AS uuid))`,
	`DELETE FROM subscription_cycles WHERE membership_id IN (SELECT id FROM memberships WHERE user_id = CAST(@id AS uuid))`,

	`DELETE FROM career_plan_steps WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM career_plans WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM cv_job_checks WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM education_logs WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM user_educations WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM exploration_activities WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM portfolio_activities WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM portfolio_semesters WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM public_profiles WHERE user_id = CAST(@id AS uuid)`,
	`DELETE FROM personas WHERE user_id = @id`,
	`DELETE FROM sessions WHERE user_id = @id`,

	`DELETE FROM users WHERE id = CAST(@id AS uuid)`,
}

// Delete removes the account for good. It either finishes completely or
// changes nothing.
func (s Service) Delete(ctx context.Context, userID string) error {
	if err := s.settle(ctx, userID); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock keeps a payment from settling on the account meanwhile.
		var user entity.User
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", userID).Take(&user).Error
		if err != nil {
			return myerror.DatabaseError(err)
		}
		if user.Role == entity.RoleAdmin {
			return myerror.New("Akun admin tidak bisa dihapus dari aplikasi.", myerror.Error_Unauthorized)
		}

		var unpaid int64
		if err := tx.Model(&entity.PaymentTransactions{}).
			Where("user_id = ? AND payment_status = ? AND (expires_at IS NULL OR expires_at > now())", userID, entity.PaymentStatusPending).
			Count(&unpaid).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		if unpaid > 0 {
			return myerror.New("Masih ada tagihan yang belum dibayar. Batalkan dulu di Riwayat Transaksi, lalu coba lagi.", myerror.Error_RecordAlreadyExist)
		}

		// REXTRA-AI creates this table and keeps test texts in it for 2 hours.
		var aiCache *string
		if err := tx.Raw("SELECT to_regclass('ai_cache')::text").Scan(&aiCache).Error; err != nil {
			return myerror.DatabaseError(err)
		}
		all := statements
		if aiCache != nil {
			all = append([]string{`DELETE FROM ai_cache WHERE key IN (
				SELECT 'ikigai:content:' || session_token FROM careerprofile_test_sessions WHERE user_id = CAST(@id AS uuid))`}, statements...)
		}
		for _, q := range all {
			if err := tx.Exec(q, map[string]any{"id": userID}).Error; err != nil {
				return myerror.DatabaseError(err)
			}
		}

		if err := MarkDeleted(tx, user.Email); err != nil {
			return myerror.DatabaseError(err)
		}

		// Last, so that a failure here still rolls the rest back. If only the
		// commit fails, the next Google login simply makes a new sign-in.
		if err := s.forget(ctx, user); err != nil {
			log.Printf("[ACCOUNT] firebase: %v", err)
			return myerror.New("Akun belum bisa dihapus. Coba lagi sebentar.", myerror.SystemError)
		}
		return nil
	})
}

// settle activates a payment that Xendit has but this server has not heard of
// yet, and then stops once: the user agreed to lose their data before knowing
// about that purchase. Trying again deletes the account. An unreachable
// Xendit does not hold up the deletion.
func (s Service) settle(ctx context.Context, userID string) error {
	if s.payments == nil {
		return nil
	}
	var bills []string
	if err := s.db.WithContext(ctx).Model(&entity.PaymentTransactions{}).
		Where("user_id = ? AND payment_status IN ? AND payment_external_id <> '' AND created_at > ?", userID,
			[]entity.PaymentStatus{entity.PaymentStatusPending, entity.PaymentStatusCanceled, entity.PaymentStatusExpired}, time.Now().AddDate(0, 0, -7)).
		Order("created_at DESC").Limit(5).Pluck("transaction_id", &bills).Error; err != nil {
		return myerror.DatabaseError(err)
	}
	if len(bills) == 0 {
		return nil
	}
	limited, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	for _, id := range bills {
		if err := s.payments.SyncWithGateway(limited, id); err != nil {
			log.Printf("[ACCOUNT] check of bill %s: %v", id, err)
		}
	}
	var paid int64
	if err := s.db.WithContext(ctx).Model(&entity.PaymentTransactions{}).
		Where("transaction_id IN ? AND payment_status = ?", bills, entity.PaymentStatusPaid).Count(&paid).Error; err != nil {
		return myerror.DatabaseError(err)
	}
	if paid > 0 {
		return myerror.New("Pembayaranmu baru saja masuk dan sudah aktif di akun ini. Lihat dulu di Riwayat Transaksi. Kalau tetap ingin menghapus akun, coba lagi.", myerror.Error_RecordAlreadyExist)
	}
	return nil
}

// forget removes the user's Firebase sign-ins: the Google one, found by email,
// and the one live updates use, named after the user id.
func (s Service) forget(ctx context.Context, user entity.User) error {
	if s.firebase == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, firebaseTimeout)
	defer cancel()
	uids := []string{user.ID.String()}
	record, err := s.firebase.GetUserByEmail(ctx, user.Email)
	if err == nil {
		uids = append(uids, record.UID)
	} else if !auth.IsUserNotFound(err) {
		return err
	}
	for _, uid := range uids {
		if err := s.firebase.DeleteUser(ctx, uid); err != nil && !auth.IsUserNotFound(err) {
			return err
		}
	}
	return nil
}
