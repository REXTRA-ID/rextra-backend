package migrations

import "gorm.io/gorm"

// AddRealtimeOutbox creates the queue of changes to mirror to Firestore and
// the triggers that fill it. Triggers are used because token_wallet is also
// written by REXTRA-AI, not only by this service. The queue keeps one row per
// entity, so it does not grow while Firestore is off or unreachable.
func AddRealtimeOutbox(db *gorm.DB) error {
	stmts := []string{
		`CREATE SEQUENCE IF NOT EXISTS realtime_outbox_version`,
		`CREATE TABLE IF NOT EXISTS realtime_outbox (
			topic      varchar(20)  NOT NULL,
			entity_id  varchar(100) NOT NULL,
			user_id    uuid         NOT NULL,
			version    bigint       NOT NULL DEFAULT nextval('realtime_outbox_version'),
			PRIMARY KEY (topic, entity_id)
		)`,
		`CREATE OR REPLACE FUNCTION realtime_wallet_changed() RETURNS trigger LANGUAGE plpgsql AS $$
		DECLARE r token_wallet%ROWTYPE;
		BEGIN
			IF TG_OP = 'DELETE' THEN r := OLD; ELSE r := NEW; END IF;
			INSERT INTO realtime_outbox (topic, entity_id, user_id)
			VALUES ('wallet', r.user_id::text, r.user_id)
			ON CONFLICT (topic, entity_id) DO UPDATE SET version = nextval('realtime_outbox_version');
			RETURN NULL;
		END $$`,
		`CREATE OR REPLACE FUNCTION realtime_payment_changed() RETURNS trigger LANGUAGE plpgsql AS $$
		DECLARE r payment_transactions%ROWTYPE;
		BEGIN
			IF TG_OP = 'DELETE' THEN r := OLD; ELSE r := NEW; END IF;
			INSERT INTO realtime_outbox (topic, entity_id, user_id)
			VALUES ('payment', r.transaction_id, r.user_id)
			ON CONFLICT (topic, entity_id) DO UPDATE SET version = nextval('realtime_outbox_version');
			RETURN NULL;
		END $$`,
		`CREATE OR REPLACE TRIGGER realtime_wallet_write AFTER INSERT OR DELETE ON token_wallet
			FOR EACH ROW EXECUTE FUNCTION realtime_wallet_changed()`,
		`CREATE OR REPLACE TRIGGER realtime_wallet_update AFTER UPDATE ON token_wallet
			FOR EACH ROW WHEN (OLD.balance IS DISTINCT FROM NEW.balance) EXECUTE FUNCTION realtime_wallet_changed()`,
		`CREATE OR REPLACE TRIGGER realtime_payment_write AFTER INSERT OR DELETE ON payment_transactions
			FOR EACH ROW EXECUTE FUNCTION realtime_payment_changed()`,
		`CREATE OR REPLACE TRIGGER realtime_payment_update AFTER UPDATE ON payment_transactions
			FOR EACH ROW WHEN (OLD.payment_status IS DISTINCT FROM NEW.payment_status) EXECUTE FUNCTION realtime_payment_changed()`,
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
