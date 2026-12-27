package migrations

import "gorm.io/gorm"

// RenamePlanProToPlus renames the paid tier "Pro" to "Plus" (Rextra Club:
// Basic, Plus, Max) in every place that stores a plan name. It keeps the
// plan row's id, so memberships and durations stay linked, and does nothing
// once no "Pro" is left.
func RenamePlanProToPlus(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		stmts := []string{
			`UPDATE membership_plans SET plan_name = 'Plus'
			   WHERE plan_name = 'Pro'
			     AND NOT EXISTS (SELECT 1 FROM membership_plans WHERE plan_name = 'Plus')`,
			`UPDATE memberships SET plan_name = 'Plus' WHERE plan_name = 'Pro'`,
			`UPDATE subscription_cycles SET plan_name = 'Plus' WHERE plan_name = 'Pro'`,
			`UPDATE payment_transactions SET to_plan = 'Plus' WHERE to_plan = 'Pro'`,
			`UPDATE payment_transactions SET from_plan = 'Plus' WHERE from_plan = 'Pro'`,
			`UPDATE discounts
			    SET membership_plan_targets = (
			      SELECT jsonb_agg(CASE WHEN t = '"Pro"'::jsonb THEN '"Plus"'::jsonb ELSE t END)
			        FROM jsonb_array_elements(membership_plan_targets) t)
			  WHERE jsonb_typeof(membership_plan_targets) = 'array'
			    AND membership_plan_targets @> '["Pro"]'::jsonb`,
		}
		for _, q := range stmts {
			if err := tx.Exec(q).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
