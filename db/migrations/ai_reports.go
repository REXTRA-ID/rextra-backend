package migrations

import "gorm.io/gorm"

// AddAIReports creates the complaints about AI results. They go when the
// account goes.
func AddAIReports(db *gorm.DB) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS ai_reports (
			id          uuid         PRIMARY KEY,
			user_id     uuid         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			feature     varchar(30)  NOT NULL,
			reference   varchar(100) NOT NULL DEFAULT '',
			reason      varchar(30)  NOT NULL,
			note        text         NOT NULL DEFAULT '',
			content     text         NOT NULL,
			status      varchar(20)  NOT NULL DEFAULT 'open',
			created_at  timestamptz  NOT NULL,
			resolved_at timestamptz
		)`,
		`CREATE INDEX IF NOT EXISTS idx_ai_reports_user ON ai_reports (user_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_ai_reports_status ON ai_reports (status, created_at)`,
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
