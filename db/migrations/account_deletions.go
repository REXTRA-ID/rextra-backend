package migrations

import "gorm.io/gorm"

// AddAccountDeletions keeps what outlives a deleted account: for one month a
// keyed hash of its email, which shortens the free trial of a new account,
// and the date its anonymous purchases go, ten years later. purge_after is only ever set when
// an account is deleted.
func AddAccountDeletions(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS deleted_emails (
				hash       text        PRIMARY KEY,
				deleted_at timestamptz NOT NULL
			)`,
			`ALTER TABLE payment_transactions ADD COLUMN IF NOT EXISTS purge_after timestamptz`,
			`CREATE INDEX IF NOT EXISTS idx_payment_transactions_purge ON payment_transactions (purge_after) WHERE purge_after IS NOT NULL`,
		} {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
