package account

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"

	"gorm.io/gorm"
)

// What outlives an account (user's decisions, 2026-12-31): the anonymous
// purchases for ten years, as tax law asks of bookkeeping (UU KUP art. 28(11)),
// and for one month a mark that the email had an account, which shortens the
// free trial of the next one.

// emailHash is keyed, so the table alone does not tell whose email it was.
func emailHash(email string) string {
	h := hmac.New(sha256.New, []byte("deleted-email:"+os.Getenv("JWT_SECRET")))
	h.Write([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(h.Sum(nil))
}

// MarkDeleted remembers the email for a month; a second deletion starts the
// month again.
func MarkDeleted(tx *gorm.DB, email string) error {
	return tx.Exec("INSERT INTO deleted_emails (hash, deleted_at) VALUES (?, now()) ON CONFLICT (hash) DO UPDATE SET deleted_at = now()",
		emailHash(email)).Error
}

// RecentlyDeleted tells whether an account with this email was deleted less
// than a month ago.
func RecentlyDeleted(ctx context.Context, db *gorm.DB, email string) (bool, error) {
	var found bool
	err := db.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM deleted_emails WHERE hash = ? AND deleted_at > now() - interval '1 month')",
		emailHash(email)).Scan(&found).Error
	return found, err
}

// Purge removes what has been kept long enough. An account that still exists
// never loses a purchase.
func Purge(ctx context.Context, db *gorm.DB) error {
	const due = `p.purge_after <= now() AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = p.user_id)`
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, q := range []string{
			`DELETE FROM discount_redemptions d USING payment_transactions p WHERE d.transaction_id = p.transaction_id AND ` + due,
			`DELETE FROM payment_transactions p WHERE ` + due,
			`DELETE FROM deleted_emails WHERE deleted_at <= now() - interval '1 month'`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
