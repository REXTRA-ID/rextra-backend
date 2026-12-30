package migrations

import (
	"strings"

	"gorm.io/gorm"
)

// AddPhotoDeletions lets photos live in Cloud Storage. The triggers queue an
// object once no row names it any more, also when the account is deleted and
// the photo row goes with it.
func AddPhotoDeletions(db *gorm.DB) error {
	stmts := []string{
		`ALTER TABLE user_photos ALTER COLUMN image DROP NOT NULL`,
		`ALTER TABLE user_photos ADD COLUMN IF NOT EXISTS object_key text`,
		`CREATE TABLE IF NOT EXISTS photo_deletions (
			object_key text        PRIMARY KEY,
			due_at     timestamptz NOT NULL
		)`,
		`CREATE OR REPLACE FUNCTION queue_photo_deletion() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			INSERT INTO photo_deletions (object_key, due_at) VALUES (OLD.object_key, now())
				ON CONFLICT (object_key) DO UPDATE SET due_at = now();
			RETURN NULL;
		END $$`,
	}
	for _, table := range []string{"user_photos", "profile_photos"} {
		for _, q := range []string{
			`DROP TRIGGER IF EXISTS {t}_deleted ON {t}`,
			`CREATE TRIGGER {t}_deleted AFTER DELETE ON {t}
				FOR EACH ROW WHEN (OLD.object_key IS NOT NULL) EXECUTE FUNCTION queue_photo_deletion()`,
			`DROP TRIGGER IF EXISTS {t}_replaced ON {t}`,
			`CREATE TRIGGER {t}_replaced AFTER UPDATE ON {t}
				FOR EACH ROW WHEN (OLD.object_key IS NOT NULL AND OLD.object_key IS DISTINCT FROM NEW.object_key)
				EXECUTE FUNCTION queue_photo_deletion()`,
		} {
			stmts = append(stmts, strings.ReplaceAll(q, "{t}", table))
		}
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
