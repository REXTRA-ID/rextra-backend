package migrations

import "gorm.io/gorm"

// AddPhotoDeletions lets photos live in Cloud Storage. The trigger queues an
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
		`DROP TRIGGER IF EXISTS user_photos_deleted ON user_photos`,
		`CREATE TRIGGER user_photos_deleted AFTER DELETE ON user_photos
			FOR EACH ROW WHEN (OLD.object_key IS NOT NULL) EXECUTE FUNCTION queue_photo_deletion()`,
		`DROP TRIGGER IF EXISTS user_photos_replaced ON user_photos`,
		`CREATE TRIGGER user_photos_replaced AFTER UPDATE ON user_photos
			FOR EACH ROW WHEN (OLD.object_key IS NOT NULL AND OLD.object_key IS DISTINCT FROM NEW.object_key)
			EXECUTE FUNCTION queue_photo_deletion()`,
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
