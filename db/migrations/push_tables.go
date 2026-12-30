package migrations

import "gorm.io/gorm"

// AddPushTables creates the phones that get notifications and the record of
// what each one already got. The indexes serve the sender, which looks for
// recent payment results every few seconds.
func AddPushTables(db *gorm.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS push_devices (
			token      text         PRIMARY KEY,
			user_id    uuid         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			project_id varchar(100) NOT NULL,
			platform   varchar(20)  NOT NULL,
			created_at timestamptz  NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_push_devices_user ON push_devices (user_id)`,
		`CREATE TABLE IF NOT EXISTS push_sent (
			token   text         NOT NULL REFERENCES push_devices(token) ON DELETE CASCADE,
			key     varchar(200) NOT NULL,
			sent_at timestamptz  NOT NULL,
			PRIMARY KEY (token, key)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_payment_transactions_updated_at ON payment_transactions (updated_at)`,
		`CREATE INDEX IF NOT EXISTS idx_payment_transactions_pending_expiry ON payment_transactions (expires_at) WHERE payment_status = 'pending'`,
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, q := range stmts {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
